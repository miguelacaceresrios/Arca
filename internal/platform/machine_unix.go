//go:build !windows

package platform

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

var ioregUUID = regexp.MustCompile(`"IOPlatformUUID"\s*=\s*"([^"]+)"`)

// machineID usa /etc/machine-id en Linux y el IOPlatformUUID en macOS.
func machineID() (string, error) {
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
		if err != nil {
			return "", err
		}
		if m := ioregUUID.FindSubmatch(out); m != nil {
			return string(m[1]), nil
		}
		return "", errors.New("IOPlatformUUID no encontrado")
	}
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) != "" {
			return string(b), nil
		}
	}
	return "", errors.New("machine-id no encontrado")
}
