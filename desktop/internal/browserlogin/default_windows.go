//go:build windows

package browserlogin

import (
	"syscall"
	"unsafe"
)

// defaultFamily reads the http handler ProgId the user chose (HKCU UserChoice).
func defaultFamily(goos string) string {
	if goos != "windows" {
		return "chrome"
	}
	var k syscall.Handle
	p, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\Shell\Associations\UrlAssociations\http\UserChoice`)
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, p, 0, syscall.KEY_READ, &k) != nil {
		return "chrome"
	}
	defer syscall.RegCloseKey(k)
	name, _ := syscall.UTF16PtrFromString("ProgId")
	buf := make([]uint16, 256)
	n := uint32(len(buf) * 2)
	var typ uint32
	if syscall.RegQueryValueEx(k, name, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n) != nil {
		return "chrome"
	}
	return familyOf(syscall.UTF16ToString(buf))
}
