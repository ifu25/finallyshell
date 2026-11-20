package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/remotefs"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func TestEditorSudoOptions(t *testing.T) {
	a, p := testApp(t)
	saved := savedHosts(a)

	a.newConnection()
	tt := editorWindow(t, a, p)

	// Unchecked by default, pre-filled with the WinSCP-style defaults.
	if box, ok := tt.AccessByRole(ui.RoleCheckBox, locales.SudoElevate()); !ok || box.Checked {
		t.Fatalf("sudo checkbox = %+v, ok=%v; want unchecked", box, ok)
	}
	if got := fieldValue(t, tt, locales.FieldSudoShell()); got != config.DefaultSudoShellCommand {
		t.Errorf("shell command = %q, want %q", got, config.DefaultSudoShellCommand)
	}
	if got := fieldValue(t, tt, locales.FieldSudoSftp()); got != config.DefaultSudoSFTPCommand {
		t.Errorf("sftp server = %q, want %q", got, config.DefaultSudoSFTPCommand)
	}

	// Saving a host without checking sudo omits the sudo keys from JSON.
	typeInto(t, tt, locales.FieldHost(), "ubuntu.example.com")
	typeInto(t, tt, locales.FieldUser(), "ubuntu")
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	if a.windowOpen(WindowEditor) {
		t.Fatal("editor stayed open")
	}
	h := a.hosts.Hosts[0]
	if h.SudoEnabled || h.SudoShellCommand != "" || h.SudoSFTPCommand != "" {
		t.Errorf("unexpected sudo fields on saved host: %+v", h)
	}
	var raw struct {
		Hosts []map[string]any `json:"hosts"`
	}
	if err := json.Unmarshal(*saved, &raw); err != nil || len(raw.Hosts) != 1 {
		t.Fatalf("saved JSON %s: %v", *saved, err)
	}
	for _, k := range []string{"sudoEnabled", "sudoShellCommand", "sudoSftpCommand"} {
		if _, exists := raw.Hosts[0][k]; exists {
			t.Errorf("expected key %q omitted from JSON when default/disabled, got %v", k, raw.Hosts[0])
		}
	}

	// Edit the host: enable sudo and customize both commands.
	a.editConnection(h)
	tt = editorWindow(t, a, p)
	tt.Scroll(400, 300, 0, 600)
	if err := tt.Click(locales.SudoElevate()); err != nil {
		t.Fatal(err)
	}
	typeInto(t, tt, locales.FieldSudoShell(), "sudo su -")
	typeInto(t, tt, locales.FieldSudoSftp(), "sudo /usr/libexec/openssh/sftp-server")
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	if !h.SudoEnabled || h.SudoShellCommand != "sudo su -" || h.SudoSFTPCommand != "sudo /usr/libexec/openssh/sftp-server" {
		t.Errorf("saved sudo fields = (%v, %q, %q)", h.SudoEnabled, h.SudoShellCommand, h.SudoSFTPCommand)
	}

	// Reopen editor: reflects saved checkbox and custom commands.
	a.editConnection(h)
	tt = editorWindow(t, a, p)
	if box, ok := tt.AccessByRole(ui.RoleCheckBox, locales.SudoElevate()); !ok || !box.Checked {
		t.Errorf("reopened sudo checkbox = %+v, ok=%v; want checked", box, ok)
	}
	if got := fieldValue(t, tt, locales.FieldSudoShell()); got != "sudo su -" {
		t.Errorf("reopened shell command = %q", got)
	}
	if got := fieldValue(t, tt, locales.FieldSudoSftp()); got != "sudo /usr/libexec/openssh/sftp-server" {
		t.Errorf("reopened sftp server = %q", got)
	}
}

func TestSudoConnectAutoElevates(t *testing.T) {
	orig := checkRemoteWindows
	checkRemoteWindows = func(*Session) bool { return false }
	t.Cleanup(func() { checkRemoteWindows = orig })

	userDir := t.TempDir()
	sudoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(userDir, "user.txt"), []byte("u"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sudoDir, "root.txt"), []byte("r"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := sshtest.StartSFTP(t, userDir)
	srv.ServeExecSFTP(config.DefaultSudoSFTPCommand, sudoDir)

	a, p := testApp(t)
	h := &config.Host{
		ID:          "h-sudo",
		Name:        "ubuntu",
		Addr:        srv.Host,
		Port:        srv.Port,
		User:        "ubuntu",
		Auth:        config.AuthPassword,
		NoMonitor:   true,
		SudoEnabled: true,
	}
	a.hosts.Add(h)
	a.passwords[h.ID] = sshtest.Password

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openSession(h)
	s := a.current()
	t.Cleanup(a.CloseAll)

	p.until(t, "sudo sftp connected", func() bool {
		if s.hostKeyQ != nil {
			s.hostKeyQ.Answer <- true
			s.hostKeyQ = nil
		}
		return s.status == statusFailed || (s.sftp != nil && s.files.cwd != "" && !s.files.loading)
	})
	if s.status != statusConnected {
		t.Fatalf("connect failed: %v", s.err)
	}
	if !s.sftpSudo || s.sudoSFTP == nil || s.sftp != s.sudoSFTP {
		t.Fatalf("expected active sudo SFTP: sudo=%v sudoSFTP=%v sftp=%v", s.sftpSudo, s.sudoSFTP, s.sftp)
	}
	if !tt.HasText("root.txt") {
		t.Errorf("expected root.txt from sudo SFTP; entries=%+v", s.files.entries)
	}

	// Shell should have received "sudo -i\n".
	p.until(t, "shell received sudo -i", func() bool {
		return strings.Contains(srv.ShellInput(0), config.DefaultSudoShellCommand+"\n")
	})

	// Toggle button should be enabled and checked; clicking switches to normal user SFTP.
	if box, ok := tt.AccessByRole(ui.RoleToggleButton, locales.SudoFileManager()); !ok || !box.Checked || box.Disabled {
		t.Fatalf("toggle button = %+v, ok=%v; want enabled+checked", box, ok)
	}
	if err := tt.Click(locales.SudoFileManager()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "switched to user sftp", func() bool {
		return !s.sftpSwitching && !s.sftpSudo && s.userSFTP != nil && !s.files.loading
	})
	if s.sftp != s.userSFTP {
		t.Errorf("expected active userSFTP after toggle")
	}
	if box, ok := tt.AccessByRole(ui.RoleToggleButton, locales.SudoFileManager()); !ok || box.Checked || box.Disabled {
		t.Errorf("toggle button after switch = %+v, ok=%v; want enabled+unchecked", box, ok)
	}

	// Clicking again reuses the cached sudoSFTP immediately.
	cachedSudo := s.sudoSFTP
	if err := tt.Click(locales.SudoFileManager()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "switched back to sudo sftp", func() bool {
		return !s.sftpSwitching && s.sftpSudo && !s.files.loading
	})
	if s.sudoSFTP != cachedSudo || s.sftp != cachedSudo {
		t.Errorf("expected cached sudoSFTP to be reused")
	}
}

func TestSudoButtonDisabledWhenNotEnabledOrWindows(t *testing.T) {
	userDir := t.TempDir()
	sudoDir := t.TempDir()
	srv := sshtest.StartSFTP(t, userDir)
	srv.ServeExecSFTP(config.DefaultSudoSFTPCommand, sudoDir)

	a, p := testApp(t)
	h := &config.Host{
		ID:          "h-normal",
		Name:        "ubuntu",
		Addr:        srv.Host,
		Port:        srv.Port,
		User:        "ubuntu",
		Auth:        config.AuthPassword,
		NoMonitor:   true,
		SudoEnabled: false,
	}
	a.hosts.Add(h)
	a.passwords[h.ID] = sshtest.Password

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openSession(h)
	s := a.current()
	t.Cleanup(a.CloseAll)

	p.until(t, "normal sftp connected", func() bool {
		if s.hostKeyQ != nil {
			s.hostKeyQ.Answer <- true
			s.hostKeyQ = nil
		}
		return s.status == statusFailed || (s.sftp != nil && s.files.cwd != "" && !s.files.loading)
	})
	if s.sftpSudo || s.userSFTP == nil {
		t.Fatalf("expected normal SFTP mode on connect")
	}
	if got := srv.ShellInput(0); strings.Contains(got, "sudo") {
		t.Errorf("shell unexpectedly received sudo when disabled: %q", got)
	}

	// When SudoEnabled is false, the button must be disabled and ignore clicks.
	if box, ok := tt.AccessByRole(ui.RoleToggleButton, locales.SudoFileManager()); !ok || !box.Disabled || box.Checked {
		t.Fatalf("unchecked host sudo button = %+v, ok=%v; want disabled+unchecked", box, ok)
	}
	_ = tt.Click(locales.SudoFileManager())
	tt.Frame()
	if s.sftpSudo || s.sftpSwitching || s.sudoSFTP != nil {
		t.Errorf("disabled sudo button unexpectedly triggered switch")
	}

	// Even if SudoEnabled is true, a remote Windows path disables the button.
	h.SudoEnabled = true
	s.files.cwd = "/D:/GSCloud/tools/update/patchfiles"
	tt.Frame()
	if !isRemoteWindows(s) {
		t.Fatal("expected /D:/... to be detected as remote Windows path")
	}
	if box, ok := tt.AccessByRole(ui.RoleToggleButton, locales.SudoFileManager()); !ok || !box.Disabled || box.Checked {
		t.Fatalf("windows host sudo button = %+v, ok=%v; want disabled+unchecked", box, ok)
	}
	a.toggleSFTPSudo(s)
	if s.sftpSudo || s.sftpSwitching || s.sudoSFTP != nil {
		t.Errorf("windows host unexpectedly allowed sudo toggle")
	}
}

func TestSudoFileManagerToggleErrorKeepsNormalSFTP(t *testing.T) {
	orig := checkRemoteWindows
	checkRemoteWindows = func(*Session) bool { return false }
	t.Cleanup(func() { checkRemoteWindows = orig })

	userDir := t.TempDir()
	srv := sshtest.StartSFTP(t, userDir)
	srv.FailExec(config.DefaultSudoSFTPCommand, "sudo: a password is required")

	a, p := testApp(t)
	h := &config.Host{
		ID:          "h-fail",
		Name:        "ubuntu",
		Addr:        srv.Host,
		Port:        srv.Port,
		User:        "ubuntu",
		Auth:        config.AuthPassword,
		NoMonitor:   true,
		SudoEnabled: true,
	}
	a.hosts.Add(h)
	a.passwords[h.ID] = sshtest.Password

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openSession(h)
	s := a.current()
	t.Cleanup(a.CloseAll)

	// Initial sudo SFTP fails with the server's stderr message.
	p.until(t, "initial sudo error shown", func() bool {
		if s.hostKeyQ != nil {
			s.hostKeyQ.Answer <- true
			s.hostKeyQ = nil
		}
		return s.status == statusConnected && s.files.err != nil
	})
	if !strings.Contains(s.files.err.Error(), "a password is required") {
		t.Errorf("expected stderr in error, got %q", s.files.err.Error())
	}

	// Simulate switching from working normal SFTP to a failing sudo SFTP:
	// normal SFTP stays intact and error is reported.
	sc, err := remotefs.NewClient(s.client)
	if err != nil {
		t.Fatal(err)
	}
	s.userSFTP = sc
	s.sftp = sc
	s.sftpSudo = false
	s.files.err = nil
	tt.Frame()

	if err := tt.Click(locales.SudoFileManager()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "toggle sudo error shown", func() bool {
		return !s.sftpSwitching && s.files.err != nil
	})
	if s.sftpSudo || s.sftp != sc || s.sudoSFTP != nil {
		t.Errorf("failed sudo toggle corrupted state: sudo=%v same=%v sudoSFTP=%v", s.sftpSudo, s.sftp == sc, s.sudoSFTP)
	}
	if !strings.Contains(s.files.err.Error(), "a password is required") {
		t.Errorf("expected stderr in error, got %q", s.files.err.Error())
	}
}
