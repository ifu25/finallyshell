//go:build !windows

package app

func systemClipboardFiles() []string {
	return nil
}
