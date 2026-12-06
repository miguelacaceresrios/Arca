//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

// keyWow64_64Key fuerza la vista de 64 bits del registro.
const keyWow64_64Key = 0x0100

// machineID lee HKLM\SOFTWARE\Microsoft\Cryptography\MachineGuid, que Windows genera al instalarse.
func machineID() (string, error) {
	var h syscall.Handle
	path, _ := syscall.UTF16PtrFromString(`SOFTWARE\Microsoft\Cryptography`)
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_READ|keyWow64_64Key, &h); err != nil {
		return "", err
	}
	defer syscall.RegCloseKey(h)
	name, _ := syscall.UTF16PtrFromString("MachineGuid")
	var typ uint32
	buf := make([]uint16, 128)
	n := uint32(len(buf) * 2)
	if err := syscall.RegQueryValueEx(h, name, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
		return "", err
	}
	return syscall.UTF16ToString(buf), nil
}
