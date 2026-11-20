package monitor

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"golang.org/x/crypto/ssh"
)

// OSType represents the remote target's operating system family.
type OSType string

const (
	OSTypeLinux   OSType = "linux"
	OSTypeWindows OSType = "windows"
	OSTypeDarwin  OSType = "darwin"
	OSTypeUnknown OSType = "unknown"
)

var (
	osMutex sync.Mutex
	osCache = make(map[*ssh.Client]OSType)
)

// CachedOS returns the cached OS type for client, or OSTypeUnknown when it
// has not been probed yet.
func CachedOS(client *ssh.Client) OSType {
	return getCachedOS(client)
}

func getCachedOS(client *ssh.Client) OSType {
	if client == nil {
		return OSTypeUnknown
	}
	osMutex.Lock()
	defer osMutex.Unlock()
	return osCache[client]
}

func setCachedOS(client *ssh.Client, os OSType) {
	if client == nil {
		return
	}
	osMutex.Lock()
	osCache[client] = os
	osMutex.Unlock()
}

// encodePowershellCommand encodes a PowerShell script into a base64 UTF-16LE string
// suitable for passing via -EncodedCommand.
func encodePowershellCommand(script string) string {
	runes := utf16.Encode([]rune(script))
	b := make([]byte, len(runes)*2)
	for i, r := range runes {
		binary.LittleEndian.PutUint16(b[i*2:], r)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func extractJSONFromMarkers(out string) (string, error) {
	const startMark = "---FINALLYSHELL_JSON_START---"
	const endMark = "---FINALLYSHELL_JSON_END---"
	start := strings.Index(out, startMark)
	if start == -1 {
		return "", fmt.Errorf("missing json start marker in output: %s", out)
	}
	start += len(startMark)
	end := strings.Index(out[start:], endMark)
	if end == -1 {
		return "", fmt.Errorf("missing json end marker in output: %s", out)
	}
	return strings.TrimSpace(out[start : start+end]), nil
}

// DetectOS detects the operating system of the remote SSH server.
func DetectOS(ctx context.Context, client *ssh.Client) OSType {
	if client == nil {
		return OSTypeUnknown
	}
	osMutex.Lock()
	if os, ok := osCache[client]; ok {
		osMutex.Unlock()
		return os
	}
	osMutex.Unlock()

	os := detectOSRemote(ctx, client)

	osMutex.Lock()
	osCache[client] = os
	osMutex.Unlock()
	return os
}

func detectOSRemote(ctx context.Context, client *ssh.Client) OSType {
	// First probe using "uname -s" with short timeout
	out, err := runOutput(client, "uname -s", 3*time.Second)
	if err == nil {
		out = strings.TrimSpace(out)
		if strings.HasPrefix(out, "Linux") {
			return OSTypeLinux
		}
		if strings.HasPrefix(out, "Darwin") {
			return OSTypeDarwin
		}
	}

	// Probe if it's Windows using EncodedCommand
	enc := encodePowershellCommand(`Write-Output "FINALLYSHELL_WINDOWS"`)
	cmd := "powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " + enc
	out, err = runOutput(client, cmd, 5*time.Second)
	if err == nil && strings.Contains(out, "FINALLYSHELL_WINDOWS") {
		return OSTypeWindows
	}

	// Probe if it's Windows with CMD
	out, err = runOutput(client, `cmd.exe /c "echo FINALLYSHELL_WINDOWS"`, 3*time.Second)
	if err == nil && strings.Contains(out, "FINALLYSHELL_WINDOWS") {
		return OSTypeWindows
	}

	return OSTypeLinux
}

const winSysInfoScript = `$ProgressPreference = 'SilentlyContinue'
$ErrorActionPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$os = Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue
$cpu = Get-CimInstance Win32_Processor -ErrorAction SilentlyContinue | Select-Object -First 1
$cs = Get-CimInstance Win32_ComputerSystem -ErrorAction SilentlyContinue
$disks = Get-CimInstance Win32_DiskDrive -ErrorAction SilentlyContinue
$adapters = Get-CimInstance Win32_NetworkAdapterConfiguration -Filter "IPEnabled = True" -ErrorAction SilentlyContinue

$uptime = 0
if ($os.LastBootUpTime) {
    $uptime = [int]((Get-Date) - $os.LastBootUpTime).TotalSeconds
}

$addrs = @()
foreach ($a in $adapters) {
    $desc = $a.Description
    foreach ($ip in $a.IPAddress) {
        $addrs += [PSCustomObject]@{ Iface = $desc; Addr = $ip }
    }
}

$diskList = @()
foreach ($d in $disks) {
    $diskList += [PSCustomObject]@{ Name = $d.DeviceID; Size = [uint64]$d.Size; Model = $d.Model }
}

$swap = 0
if ($os.TotalVirtualMemorySize -gt $os.TotalVisibleMemorySize) {
    $swap = [uint64]($os.TotalVirtualMemorySize - $os.TotalVisibleMemorySize) * 1024
}

Write-Output "---FINALLYSHELL_JSON_START---"
[PSCustomObject]@{
    Hostname = $env:COMPUTERNAME
    OS = $os.Caption
    KernelOS = "Windows"
    Kernel = $os.Version
    Arch = $os.OSArchitecture
    CPUModel = $cpu.Name
    CPUs = [int]$cs.NumberOfLogicalProcessors
    Cores = [int]$cpu.NumberOfCores
    MemTotal = [uint64]$os.TotalVisibleMemorySize * 1024
    SwapTotal = $swap
    UptimeSeconds = $uptime
    Addrs = $addrs
    Disks = $diskList
} | ConvertTo-Json -Depth 4 -Compress
Write-Output "---FINALLYSHELL_JSON_END---"
`

var winSysInfoEncoded = encodePowershellCommand(winSysInfoScript)

type winSysInfoResult struct {
	Hostname      string      `json:"Hostname"`
	OS            string      `json:"OS"`
	KernelOS      string      `json:"KernelOS"`
	Kernel        string      `json:"Kernel"`
	Arch          string      `json:"Arch"`
	CPUModel      string      `json:"CPUModel"`
	CPUs          int         `json:"CPUs"`
	Cores         int         `json:"Cores"`
	MemTotal      uint64      `json:"MemTotal"`
	SwapTotal     uint64      `json:"SwapTotal"`
	UptimeSeconds int64       `json:"UptimeSeconds"`
	Addrs         []winAddr   `json:"Addrs"`
	Disks         []winDiskBd `json:"Disks"`
}

type winAddr struct {
	Iface string `json:"Iface"`
	Addr  string `json:"Addr"`
}

type winDiskBd struct {
	Name  string `json:"Name"`
	Size  uint64 `json:"Size"`
	Model string `json:"Model"`
}

func readWindowsSysInfo(ctx context.Context, client *ssh.Client) (SysInfo, error) {
	cmd := "powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " + winSysInfoEncoded
	out, err := runOutput(client, cmd, 20*time.Second)
	if err != nil {
		return SysInfo{}, err
	}
	jsonStr, err := extractJSONFromMarkers(out)
	if err != nil {
		return SysInfo{}, err
	}
	var raw winSysInfoResult
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return SysInfo{}, err
	}

	info := SysInfo{
		Hostname:  strings.TrimSpace(raw.Hostname),
		OS:        strings.TrimSpace(raw.OS),
		KernelOS:  "Windows",
		Kernel:    strings.TrimSpace(raw.Kernel),
		Arch:      strings.TrimSpace(raw.Arch),
		CPUModel:  strings.TrimSpace(raw.CPUModel),
		CPUs:      raw.CPUs,
		Cores:     raw.Cores,
		MemTotal:  raw.MemTotal,
		SwapTotal: raw.SwapTotal,
		Uptime:    time.Duration(raw.UptimeSeconds) * time.Second,
	}
	for _, a := range raw.Addrs {
		if a.Addr != "" {
			info.Addrs = append(info.Addrs, Addr{
				Iface: a.Iface,
				Addr:  a.Addr,
			})
		}
	}
	for _, d := range raw.Disks {
		if d.Size > 0 {
			info.Disks = append(info.Disks, BlockDevice{
				Name:  d.Name,
				Size:  d.Size,
				Model: strings.TrimSpace(d.Model),
			})
		}
	}
	return info, nil
}

const winStatsScript = `$ProgressPreference = 'SilentlyContinue'
$ErrorActionPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$os = Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue
$cpu = (Get-CimInstance Win32_PerfFormattedData_PerfOS_Processor -Filter "Name='_Total'" -ErrorAction SilentlyContinue).PercentProcessorTime
if ($null -eq $cpu) {
    $cpu = (Get-CimInstance Win32_Processor -ErrorAction SilentlyContinue | Measure-Object -Property LoadPercentage -Average).Average
}
if ($null -eq $cpu) { $cpu = 0 }

$memTotal = [uint64]$os.TotalVisibleMemorySize * 1024
$memFree = [uint64]$os.FreePhysicalMemory * 1024

$swapTotal = 0
$swapFree = 0
if ($os.TotalVirtualMemorySize -gt $os.TotalVisibleMemorySize) {
    $swapTotal = [uint64]($os.TotalVirtualMemorySize - $os.TotalVisibleMemorySize) * 1024
}
if ($os.FreeVirtualMemory -gt $os.FreePhysicalMemory) {
    $swapFree = [uint64]($os.FreeVirtualMemory - $os.FreePhysicalMemory) * 1024
}

$disks = @(Get-CimInstance Win32_LogicalDisk -Filter "DriveType=3" -ErrorAction SilentlyContinue | ForEach-Object {
    [PSCustomObject]@{ Mount = $_.DeviceID; Avail = [uint64]$_.FreeSpace; Size = [uint64]$_.Size }
})

$net = @(Get-CimInstance Win32_PerfFormattedData_Tcpip_NetworkInterface -ErrorAction SilentlyContinue | ForEach-Object {
    [PSCustomObject]@{ Name = $_.Name; RxRate = [double]$_.BytesReceivedPersec; TxRate = [double]$_.BytesSentPersec }
})

$procs = @(Get-Process -ErrorAction SilentlyContinue | Sort-Object WorkingSet64 -Descending | Select-Object -First 5 | ForEach-Object {
    [PSCustomObject]@{ Name = $_.ProcessName; RSS = [uint64]$_.WorkingSet64; CPU = [double]$_.CPU }
})

$uptime = 0
if ($os.LastBootUpTime) {
    $uptime = [int]((Get-Date) - $os.LastBootUpTime).TotalSeconds
}

Write-Output "---FINALLYSHELL_JSON_START---"
[PSCustomObject]@{
    UptimeSeconds = $uptime
    CPU = [double]$cpu
    MemTotal = $memTotal
    MemFree = $memFree
    SwapTotal = $swapTotal
    SwapFree = $swapFree
    Disks = $disks
    Ifaces = $net
    Procs = $procs
} | ConvertTo-Json -Depth 3 -Compress
Write-Output "---FINALLYSHELL_JSON_END---"
`

var winStatsEncoded = encodePowershellCommand(winStatsScript)

type winStatsResult struct {
	UptimeSeconds int64          `json:"UptimeSeconds"`
	CPU           float64        `json:"CPU"`
	MemTotal      uint64         `json:"MemTotal"`
	MemFree       uint64         `json:"MemFree"`
	SwapTotal     uint64         `json:"SwapTotal"`
	SwapFree      uint64         `json:"SwapFree"`
	Disks         []winStatDisk  `json:"Disks"`
	Ifaces        []winStatIface `json:"Ifaces"`
	Procs         []winStatProc  `json:"Procs"`
}

type winStatDisk struct {
	Mount string `json:"Mount"`
	Avail uint64 `json:"Avail"`
	Size  uint64 `json:"Size"`
}

type winStatIface struct {
	Name   string  `json:"Name"`
	RxRate float64 `json:"RxRate"`
	TxRate float64 `json:"TxRate"`
}

type winStatProc struct {
	Name string  `json:"Name"`
	RSS  uint64  `json:"RSS"`
	CPU  float64 `json:"CPU"`
}

type winIfaceHist struct {
	RxHist []float64
	TxHist []float64
}

func runWindows(ctx context.Context, client *ssh.Client, interval, timeout time.Duration, publish func(Stats)) {
	var (
		st      Stats
		netHist = make(map[string]*winIfaceHist)
	)
	cmd := "powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " + winStatsEncoded
	tick := time.NewTicker(interval)
	defer tick.Stop()

	for {
		start := time.Now()
		if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
			return
		}
		st.Latency = time.Since(start)
		st.LatHist = pushHist(st.LatHist, float64(st.Latency.Microseconds())/1000)

		out, err := runOutput(client, cmd, timeout)
		if err == nil {
			if jsonStr, jerr := extractJSONFromMarkers(out); jerr == nil {
				var raw winStatsResult
				if uerr := json.Unmarshal([]byte(jsonStr), &raw); uerr == nil {
					st.OK = true
					st.Uptime = time.Duration(raw.UptimeSeconds) * time.Second
					st.CPU = raw.CPU
					st.MemTotal = raw.MemTotal
					if raw.MemTotal > raw.MemFree {
						st.MemUsed = raw.MemTotal - raw.MemFree
					} else {
						st.MemUsed = 0
					}
					st.SwapTotal = raw.SwapTotal
					if raw.SwapTotal > raw.SwapFree {
						st.SwapUsed = raw.SwapTotal - raw.SwapFree
					} else {
						st.SwapUsed = 0
					}

					// Disks
					var disks []Disk
					for _, d := range raw.Disks {
						if d.Size > 0 {
							disks = append(disks, Disk{
								Mount: d.Mount,
								Avail: d.Avail,
								Size:  d.Size,
							})
						}
					}
					st.Disks = disks

					// Procs
					var procs []Proc
					for _, p := range raw.Procs {
						procs = append(procs, Proc{
							Name: p.Name,
							RSS:  p.RSS,
							CPU:  p.CPU,
						})
					}
					st.Procs = procs

					// Network Interfaces & Rates
					var ifaces []Iface
					for _, ni := range raw.Ifaces {
						if ni.Name == "" {
							continue
						}
						h, ok := netHist[ni.Name]
						if !ok {
							h = &winIfaceHist{}
							netHist[ni.Name] = h
						}
						h.RxHist = pushHist(h.RxHist, ni.RxRate)
						h.TxHist = pushHist(h.TxHist, ni.TxRate)

						it := Iface{
							Name:   ni.Name,
							RxRate: ni.RxRate,
							TxRate: ni.TxRate,
							RxHist: append([]float64(nil), h.RxHist...),
							TxHist: append([]float64(nil), h.TxHist...),
						}
						ifaces = append(ifaces, it)
					}
					st.Ifaces = ifaces

					if len(ifaces) > 0 {
						selected := &ifaces[0]
						for i := range ifaces {
							if ifaces[i].RxRate+ifaces[i].TxRate > selected.RxRate+selected.TxRate {
								selected = &ifaces[i]
							}
						}
						st.Iface = selected.Name
						st.RxRate = selected.RxRate
						st.TxRate = selected.TxRate
						st.RxHist = selected.RxHist
						st.TxHist = selected.TxHist
					}
				}
			}
		}

		publish(cloneStats(st))

		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
