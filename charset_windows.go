//go:build windows

package main

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procMultiByteToWide = kernel32DLL.NewProc("MultiByteToWideChar")
)

func decodeGBKToUTF8(raw []byte) ([]byte, bool) {
	if len(raw) == 0 {
		return raw, true
	}
	for _, cp := range []uintptr{54936, 936} {
		n, _, _ := procMultiByteToWide.Call(
			cp,
			0,
			uintptr(unsafe.Pointer(&raw[0])),
			uintptr(len(raw)),
			0,
			0,
		)
		if n == 0 {
			continue
		}
		buf := make([]uint16, n)
		written, _, _ := procMultiByteToWide.Call(
			cp,
			0,
			uintptr(unsafe.Pointer(&raw[0])),
			uintptr(len(raw)),
			uintptr(unsafe.Pointer(&buf[0])),
			n,
		)
		if written > 0 {
			return []byte(string(utf16.Decode(buf[:written]))), true
		}
	}
	return raw, false
}
