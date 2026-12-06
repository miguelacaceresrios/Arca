// Package platform aísla lo que depende del sistema operativo: carpeta de datos,
// identificador del equipo y apertura de la ventana de la aplicación.
package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// AppName es el nombre de la carpeta de datos.
const AppName = "Arca"

// DataDir devuelve la carpeta donde vive la base de datos, los respaldos y los registros.
// Windows: %LOCALAPPDATA%\Arca. Linux: $XDG_DATA_HOME/arca o ~/.local/share/arca.
// macOS: ~/Library/Application Support/Arca.
func DataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, AppName), nil
		}
	case "darwin":
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, "Library", "Application Support", AppName), nil
		}
	default:
		if d := os.Getenv("XDG_DATA_HOME"); d != "" {
			return filepath.Join(d, strings.ToLower(AppName)), nil
		}
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, ".local", "share", strings.ToLower(AppName)), nil
		}
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", errors.New("no encuentro una carpeta para guardar los datos; usa -datos")
	}
	return filepath.Join(d, AppName), nil
}

// MachineID devuelve un identificador estable del equipo (no cambia al reinstalar el programa).
func MachineID() (string, error) {
	id, err := machineID()
	if err == nil && strings.TrimSpace(id) != "" {
		return strings.TrimSpace(id), nil
	}
	// Último recurso: el nombre del equipo.
	h, herr := os.Hostname()
	if herr != nil {
		if err == nil {
			err = herr
		}
		return "", err
	}
	return "host:" + h, nil
}

// UIOptions controla cómo se abre la ventana.
type UIOptions struct {
	ProfileDir  string // perfil aislado del navegador para la ventana de la app
	SilentPrint bool   // imprimir directo a la impresora predeterminada, sin diálogo
}

// OpenUI abre la interfaz en una ventana de aplicación (sin barra de direcciones) usando Edge
// o Chrome en modo app; si no hay ninguno, usa el navegador predeterminado.
func OpenUI(url string, opt UIOptions) error {
	if browser := findAppBrowser(); browser != "" {
		args := []string{
			"--app=" + url,
			"--no-first-run",
			"--no-default-browser-check",
			"--disable-features=Translate",
			// La interfaz manda latidos para saber si la ventana sigue abierta: que no se duerman.
			"--disable-background-timer-throttling",
			"--disable-renderer-backgrounding",
			"--disable-backgrounding-occluded-windows",
			"--window-size=1366,800",
		}
		if opt.ProfileDir != "" {
			args = append(args, "--user-data-dir="+opt.ProfileDir)
		}
		if opt.SilentPrint {
			args = append(args, "--kiosk-printing")
		}
		cmd := exec.Command(browser, args...)
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return openDefault(url)
}

func findAppBrowser() string {
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if base := os.Getenv(env); base != "" {
				candidates = append(candidates,
					filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
					filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
			}
		}
	case "darwin":
		candidates = []string{
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		}
	default:
		for _, name := range []string{"microsoft-edge", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func openDefault(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
