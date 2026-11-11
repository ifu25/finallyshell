package monitor

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestExtractJSONFromMarkers(t *testing.T) {
	raw := `Some random output from profile or banner
---FINALLYSHELL_JSON_START---
{"key": "value"}
---FINALLYSHELL_JSON_END---
Trailing clixml or logs
`
	got, err := extractJSONFromMarkers(raw)
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	if got != `{"key": "value"}` {
		t.Errorf("got %q, want %q", got, `{"key": "value"}`)
	}

	_, err = extractJSONFromMarkers("invalid output")
	if err == nil {
		t.Error("expected error for missing markers")
	}
}

func TestEncodePowershellCommand(t *testing.T) {
	script := "Write-Output hello"
	encoded := encodePowershellCommand(script)
	if encoded == "" {
		t.Error("encoded command should not be empty")
	}
}

func TestParseWindowsSysInfoJSON(t *testing.T) {
	sample := `{
    "Hostname":  "WIN-SERVER-2016",
    "OS":  "Microsoft Windows Server 2016 Datacenter",
    "KernelOS":  "Windows",
    "Kernel":  "10.0.14393",
    "Arch":  "64-bit",
    "CPUModel":  "Intel(R) Xeon(R) Gold 6140 CPU @ 2.30GHz",
    "CPUs":  8,
    "Cores":  4,
    "MemTotal":  17179869184,
    "SwapTotal":  34359738368,
    "UptimeSeconds":  86400,
    "Addrs":  [
        {
            "Iface":  "Ethernet0",
            "Addr":  "10.110.91.66"
        },
        {
            "Iface":  "Ethernet0",
            "Addr":  "fe80::1"
        }
    ],
    "Disks":  [
        {
            "Name":  "\\\\.\\PHYSICALDRIVE0",
            "Size":  214748364800,
            "Model":  "Virtual disk"
        }
    ]
}`

	var raw winSysInfoResult
	if err := json.Unmarshal([]byte(sample), &raw); err != nil {
		t.Fatalf("json unmarshal: %v", err)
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

	if info.Hostname != "WIN-SERVER-2016" {
		t.Errorf("hostname: got %q, want WIN-SERVER-2016", info.Hostname)
	}
	if info.OS != "Microsoft Windows Server 2016 Datacenter" {
		t.Errorf("os: got %q", info.OS)
	}
	if info.KernelOS != "Windows" {
		t.Errorf("kernelOS: got %q, want Windows", info.KernelOS)
	}
	if info.Kernel != "10.0.14393" {
		t.Errorf("kernel: got %q, want 10.0.14393", info.Kernel)
	}
	if info.CPUs != 8 || info.Cores != 4 {
		t.Errorf("cpus/cores: got %d/%d, want 8/4", info.CPUs, info.Cores)
	}
	if info.MemTotal != 17179869184 {
		t.Errorf("memTotal: got %d", info.MemTotal)
	}
	if info.SwapTotal != 34359738368 {
		t.Errorf("swapTotal: got %d", info.SwapTotal)
	}
	if info.Uptime != 24*time.Hour {
		t.Errorf("uptime: got %v, want 24h", info.Uptime)
	}
	if len(info.Addrs) != 2 || info.Addrs[0].Addr != "10.110.91.66" {
		t.Errorf("addrs: got %+v", info.Addrs)
	}
	if len(info.Disks) != 1 || info.Disks[0].Size != 214748364800 {
		t.Errorf("disks: got %+v", info.Disks)
	}
}

func TestParseWindowsStatsJSON(t *testing.T) {
	sample := `{
    "UptimeSeconds":  3600,
    "CPU":  25.5,
    "MemTotal":  16000000000,
    "MemFree":  4000000000,
    "SwapTotal":  32000000000,
    "SwapFree":  12000000000,
    "Disks":  [
        {
            "Mount":  "C:",
            "Avail":  50000000000,
            "Size":  200000000000
        },
        {
            "Mount":  "D:",
            "Avail":  100000000000,
            "Size":  500000000000
        }
    ],
    "Ifaces":  [
        {
            "Name":  "Ethernet0",
            "RxRate":  10240,
            "TxRate":  20480
        }
    ],
    "Procs":  [
        {
            "Name":  "svchost",
            "RSS":  250000000,
            "CPU":  3.5
        },
        {
            "Name":  "sqlservr",
            "RSS":  4000000000,
            "CPU":  12.0
        }
    ]
}`

	var raw winStatsResult
	if err := json.Unmarshal([]byte(sample), &raw); err != nil {
		t.Fatalf("json unmarshal: %v", err)
	}

	var st Stats
	st.OK = true
	st.Uptime = time.Duration(raw.UptimeSeconds) * time.Second
	st.CPU = raw.CPU
	st.MemTotal = raw.MemTotal
	if raw.MemTotal > raw.MemFree {
		st.MemUsed = raw.MemTotal - raw.MemFree
	}
	st.SwapTotal = raw.SwapTotal
	if raw.SwapTotal > raw.SwapFree {
		st.SwapUsed = raw.SwapTotal - raw.SwapFree
	}

	for _, d := range raw.Disks {
		st.Disks = append(st.Disks, Disk{
			Mount: d.Mount,
			Avail: d.Avail,
			Size:  d.Size,
		})
	}

	for _, p := range raw.Procs {
		st.Procs = append(st.Procs, Proc{
			Name: p.Name,
			RSS:  p.RSS,
			CPU:  p.CPU,
		})
	}

	if !st.OK {
		t.Error("st.OK should be true")
	}
	if st.Uptime != time.Hour {
		t.Errorf("uptime: got %v, want 1h", st.Uptime)
	}
	if st.CPU != 25.5 {
		t.Errorf("cpu: got %f, want 25.5", st.CPU)
	}
	if st.MemUsed != 12000000000 || st.MemTotal != 16000000000 {
		t.Errorf("mem: used %d / total %d", st.MemUsed, st.MemTotal)
	}
	if st.SwapUsed != 20000000000 || st.SwapTotal != 32000000000 {
		t.Errorf("swap: used %d / total %d", st.SwapUsed, st.SwapTotal)
	}
	if len(st.Disks) != 2 || st.Disks[0].Mount != "C:" || st.Disks[1].Mount != "D:" {
		t.Errorf("disks: got %+v", st.Disks)
	}
	if len(st.Procs) != 2 || st.Procs[0].Name != "svchost" {
		t.Errorf("procs: got %+v", st.Procs)
	}
}
