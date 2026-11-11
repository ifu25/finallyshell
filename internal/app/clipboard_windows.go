//go:build windows

package app

import (
	"syscall"
	"unsafe"
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	shell32          = syscall.NewLazyDLL("shell32.dll")
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	getClipboardData = user32.NewProc("GetClipboardData")
	dragQueryFileW   = shell32.NewProc("DragQueryFileW")
)

const cfHDROP = 15

// systemClipboardFiles retrieves the list of files copied from the system file manager (e.g. Windows Explorer).
func systemClipboardFiles() []string {
	r, _, _ := openClipboard.Call(0)
	if r == 0 {
		return nil
	}
	defer closeClipboard.Call()

	hDrop, _, _ := getClipboardData.Call(cfHDROP)
	if hDrop == 0 {
		return nil
	}

	count, _, _ := dragQueryFileW.Call(hDrop, 0xFFFFFFFF, 0, 0)
	if count == 0 {
		return nil
	}

	var files []string
	buf := make([]uint16, 1024)
	for i := uintptr(0); i < count; i++ {
		length, _, _ := dragQueryFileW.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if length > 0 {
			files = append(files, syscall.UTF16ToString(buf[:length]))
		}
	}
	return files
}
