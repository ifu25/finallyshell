package app

import (
	"context"
	"strings"

	"finallyshell/internal/icons"
	"finallyshell/internal/monitor"
	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// closeSFTP closes every SFTP client held by s and resets its SFTP mode.
func (s *Session) closeSFTP() {
	closed := map[*sftp.Client]bool{}
	for _, sc := range []*sftp.Client{s.sftp, s.userSFTP, s.sudoSFTP} {
		if sc != nil && !closed[sc] {
			closed[sc] = true
			sc.Close()
		}
	}
	s.sftp = nil
	s.userSFTP = nil
	s.sudoSFTP = nil
	s.sftpSudo = false
	s.sftpSwitching = false
}

// isRemoteWindowsClient reports whether client is known to be connected to a
// Windows SSH server from its cached OS detection or SSH server banner.
func isRemoteWindowsClient(client *ssh.Client) bool {
	if client == nil {
		return false
	}
	if monitor.CachedOS(client) == monitor.OSTypeWindows {
		return true
	}
	return strings.Contains(strings.ToLower(string(client.ServerVersion())), "windows")
}

// isWindowsRemotePath reports whether p looks like an OpenSSH-for-Windows SFTP
// path such as "/C:/Users/..." or "/D:/...".
func isWindowsRemotePath(p string) bool {
	if len(p) < 3 || p[0] != '/' || p[2] != ':' {
		return false
	}
	drive := p[1]
	if !((drive >= 'A' && drive <= 'Z') || (drive >= 'a' && drive <= 'z')) {
		return false
	}
	return len(p) == 3 || p[3] == '/'
}

// isRemoteWindows reports whether s is connected to a Windows host.
func isRemoteWindows(s *Session) bool {
	if s == nil {
		return false
	}
	return isRemoteWindowsClient(s.client) || isWindowsRemotePath(s.files.cwd)
}

// checkRemoteWindows reports whether s is connected to a Windows host;
// tests override it when simulating a Linux server on a Windows host.
var checkRemoteWindows = isRemoteWindows

// sftpSudoAllowed reports whether s may toggle sudo SFTP mode: the host must
// have sudo enabled in its connection settings and must not be a Windows host.
func sftpSudoAllowed(s *Session) bool {
	return s != nil && !s.isLocal() && s.Host != nil && s.Host.SudoEnabled && !checkRemoteWindows(s)
}

// sftpModeButton renders the one-click sudo/normal toggle in the file panel's
// toolbar. Disabled (grayed out) on Windows hosts and hosts where sudo is not
// enabled in connection settings. Active sudo mode is highlighted in danger
// red so elevated file operations are unmistakable.
func (a *App) sftpModeButton(c *ui.Context, s *Session) {
	if s == nil || s.isLocal() {
		return
	}
	win := checkRemoteWindows(s)
	hostEnabled := s.Host != nil && s.Host.SudoEnabled
	on := s.sftpSudo && !win && hostEnabled
	enabled := s.status == statusConnected && s.client != nil && !s.sftpSwitching && hostEnabled && !win
	cmd := s.Host.SudoSFTPCommandOrDefault()
	var tip string
	switch {
	case win:
		tip = locales.SudoFileManagerWindowsTip()
	case !hostEnabled:
		tip = locales.SudoFileManagerDisabledTip()
	case s.sftpSwitching:
		tip = locales.SudoFileManagerSwitching()
	case on:
		tip = locales.SudoFileManagerOnTip(cmd)
	default:
		tip = locales.SudoFileManagerOffTip(cmd)
	}
	b := ui.Row(c.Key("sftp-sudo-toggle")).Height(24).Padding(0, 7).Gap(4).AlignItems(ui.Center).Radius(5).
		Role(ui.RoleToggleButton).Checked(on).Disabled(!enabled).Label(locales.SudoFileManager()).Tooltip(tip).Shrink(0)
	color := theme.TextMuted
	switch {
	case on:
		b.Background(theme.Danger.Alpha(0.16))
		color = theme.Danger
	case enabled && b.Hovered():
		b.Background(theme.Text.Alpha(0.07))
	}
	if !enabled {
		b.Opacity(0.4)
	}
	b.Children(func() {
		ui.Icon(c, icons.Get("key-round")).FontSize(13).TextColor(color)
		t := ui.Text(c, "sudo").FontSize(11.5).TextColor(color).SingleLine()
		if on {
			t.Bold()
		}
	})
	if b.Clicked() && enabled {
		a.toggleSFTPSudo(s)
	}
}

// toggleSFTPSudo switches s's file panel between the normal SFTP subsystem and
// the configured sudo SFTP server command. Both clients are cached on the
// session so switching back and forth is instant and does not interrupt active
// transfers or open editor tabs.
func (a *App) toggleSFTPSudo(s *Session) {
	if !sftpSudoAllowed(s) || s.status != statusConnected || s.client == nil || s.sftpSwitching {
		return
	}
	wantSudo := !s.sftpSudo
	if wantSudo && s.sudoSFTP != nil {
		a.activateSFTP(s, s.sudoSFTP, true, "")
		return
	}
	if !wantSudo && s.userSFTP != nil {
		a.activateSFTP(s, s.userSFTP, false, "")
		return
	}
	s.sftpSwitching = true
	s.files.err = nil
	client := s.client
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := s.Host.SudoSFTPCommandOrDefault()
	go func() {
		var (
			sc  *sftp.Client
			err error
		)
		if wantSudo {
			sc, err = remotefs.NewClientWithCommand(ctx, client, cmd)
		} else {
			sc, err = remotefs.NewClient(client)
		}
		home := ""
		if err == nil {
			home, _ = sc.Getwd()
			if home == "" {
				home = "/"
			}
		}
		a.post(func() {
			if s.client != client || ctx.Err() != nil {
				if sc != nil {
					sc.Close()
				}
				return
			}
			s.sftpSwitching = false
			if err != nil {
				s.files.err = &sftpError{err}
				return
			}
			if wantSudo {
				s.sudoSFTP = sc
			} else {
				s.userSFTP = sc
			}
			a.activateSFTP(s, sc, wantSudo, home)
		})
	}()
}

// activateSFTP makes sc the active SFTP client for s's file panel, clears the
// cached directory tree, and refreshes the current folder (falling back to the
// client's home directory if the current folder is not readable under the new
// identity).
func (a *App) activateSFTP(s *Session, sc *sftp.Client, sudo bool, defaultDir string) {
	s.sftp = sc
	s.sftpSudo = sudo
	s.files.err = nil
	s.files.subdirs = map[string][]string{}
	s.files.treeBusy = map[string]bool{}
	if s.files.sort.Column == "" {
		s.files.sort = a.fileSort()
		s.files.sortedBy = s.files.sort
	}
	target := s.files.cwd
	if target == "" {
		if defaultDir != "" {
			target = defaultDir
		} else {
			target = "/"
		}
	}
	a.listDirMode(s, target, false, true)
}
