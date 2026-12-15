//go:build windows

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

var procGetLogicalDrives = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives")

// Roots devuelve la raíz de cada unidad (C:\, D:\, E:\...), donde puede estar una USB con paquetes.
func Roots() []string {
	mask, _, _ := procGetLogicalDrives.Call()
	var out []string
	for i := 2; i < 26; i++ { // sin A: ni B: (disqueteras)
		if mask&(1<<i) != 0 {
			out = append(out, string(rune('A'+i))+`:\`)
		}
	}
	return out
}

// shortcutDir es la carpeta de Arca en el menú Inicio del usuario.
func shortcutDir() string {
	return filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Arca")
}

// CreateShortcut crea (o reemplaza) un acceso directo en el menú Inicio y, si se pide, en el
// escritorio. Los valores van por variables de entorno para no armar código PowerShell con texto
// que venga del catálogo.
func CreateShortcut(name, target, args, icon string, desktop bool) error {
	dirs := []string{shortcutDir()}
	if desktop {
		if d := desktopDir(); d != "" {
			dirs = append(dirs, d)
		}
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
		cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
			`$s=(New-Object -ComObject WScript.Shell).CreateShortcut($env:ARCA_LNK);`+
				`$s.TargetPath=$env:ARCA_TARGET;$s.Arguments=$env:ARCA_ARGS;$s.IconLocation=$env:ARCA_ICON;`+
				`$s.WorkingDirectory=(Split-Path $env:ARCA_TARGET);$s.Save()`)
		cmd.Env = append(os.Environ(),
			"ARCA_LNK="+filepath.Join(d, safeFileName(name)+".lnk"), "ARCA_TARGET="+target,
			"ARCA_ARGS="+args, "ARCA_ICON="+icon+",0")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if out, err := cmd.CombinedOutput(); err != nil {
			return &shortcutError{err: err, out: strings.TrimSpace(string(out))}
		}
	}
	return nil
}

// RemoveShortcut borra los accesos directos de una app.
func RemoveShortcut(name string) {
	_ = os.Remove(filepath.Join(shortcutDir(), safeFileName(name)+".lnk"))
	if d := desktopDir(); d != "" {
		_ = os.Remove(filepath.Join(d, safeFileName(name)+".lnk"))
	}
}

// desktopDir es el escritorio real del usuario. No siempre es %USERPROFILE%\Desktop: con OneDrive
// suele estar en %USERPROFILE%\OneDrive\Escritorio, así que se le pregunta a Windows.
func desktopDir() string {
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "[Environment]::GetFolderPath('Desktop')")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.Output(); err == nil {
		if d := strings.TrimSpace(string(out)); d != "" {
			return d
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, "Desktop")
	}
	return ""
}
