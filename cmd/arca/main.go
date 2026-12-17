// Arca: el launcher de las apps de Isometrical. Muestra el catálogo (de internet o de una
// memoria USB), activa los códigos del equipo e instala, actualiza y abre cada app.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/license"
	"github.com/miguelacaceresrios/arca/internal/platform"
	"github.com/miguelacaceresrios/arca/internal/selfupdate"
	"github.com/miguelacaceresrios/arca/internal/ui"
)

var version = "0.1.0-dev"

const (
	defaultPort = 47790
	idleTimeout = 90 * time.Second // sin latidos de la ventana: se cerró
)

func main() {
	dataFlag := flag.String("datos", "", "carpeta de Arca (por defecto %LOCALAPPDATA%\\Arca)")
	addrFlag := flag.String("dir", "", "dirección de escucha (por defecto 127.0.0.1:47790)")
	noUI := flag.Bool("sin-ventana", false, "no abrir la ventana ni cerrarse solo (desarrollo)")
	openFlag := flag.String("abrir", "", "abre una app instalada sin mostrar Arca (lo usan los accesos directos)")
	catalogFlag := flag.String("catalogo", catalog.DefaultURL, "dirección del catálogo en internet (vacío: solo USB)")
	searchFlag := flag.String("buscar-en", "", "carpeta extra que contiene ArcaPaquetes (desarrollo)")
	resume := flag.Bool("reanudar", false, "(interno) arranque tras actualizarse: no abre otra ventana")
	showVersion := flag.Bool("version", false, "muestra la versión")
	flag.Parse()

	if *showVersion {
		fmt.Println("Arca", version)
		return
	}
	root := *dataFlag
	if root == "" {
		var err error
		if root, err = platform.DataDir(); err != nil {
			fatal(nil, "No se encontró la carpeta de datos", err)
		}
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		fatal(nil, "No se pudo crear la carpeta de Arca", err)
	}
	logger, closeLog := setupLogging(root)
	defer closeLog()

	restart := make(chan string, 1)
	pub, err := license.PublicKey()
	if err != nil {
		fatal(logger, "Llave de licencias inválida en este ejecutable", err)
	}
	raw, err := platform.MachineID()
	if err != nil {
		logger.Warn("no se pudo leer el identificador del equipo", "error", err)
	}
	exe, _ := os.Executable()
	selfupdate.Cleanup(exe) // restos de una actualización anterior
	if *resume {
		// Recién actualizado: la versión anterior todavía se está cerrando y Windows no deja
		// borrar su .exe. Se reintenta cuando ya terminó.
		go func() {
			for i := 0; i < 6; i++ {
				time.Sleep(10 * time.Second)
				selfupdate.Cleanup(exe)
				if _, err := os.Stat(selfupdate.Backup(exe)); os.IsNotExist(err) {
					return
				}
			}
		}()
	}
	var extra []string
	if exe != "" {
		extra = append(extra, filepath.Dir(exe)) // ArcaPaquetes al lado de arca.exe (USB que trae todo)
	}
	if *searchFlag != "" {
		extra = append(extra, *searchFlag)
	}
	// Con -datos es una prueba o desarrollo: no se copia arca.exe ni se crean accesos directos,
	// para no ensuciar el escritorio ni apuntar accesos a una copia de prueba.
	devMode := *dataFlag != "" || *noUI
	installed := exe
	if !devMode {
		installed = selfInstall(root, exe, logger)
	}
	srv, err := ui.New(ui.Config{
		Version: version, Root: root, Machine: license.MachineCode(raw), PublicKey: pub, DevKey: license.IsDevKey(),
		CatalogURL: strings.TrimSpace(*catalogFlag), Exe: installed, ExtraRoots: extra, Shortcuts: !devMode, Logger: logger,
		SkipSelfVersion: readFailed(root),
		OnSelfUpdate: func(newExe string) {
			select {
			case restart <- newExe:
			default: // ya hay un reinicio en curso
			}
		},
	})
	if err != nil {
		fatal(logger, "No se pudo iniciar Arca", err)
	}
	// Arca se actualizó solo (sin ventana) la vez pasada: se cuenta al abrir la ventana.
	if *openFlag == "" {
		if v := takeUpdated(root); v == version {
			srv.Notify("ok", "Arca se actualizó sola a la versión "+v+". Tus programas y datos siguen igual.")
		}
	}
	if fi, err := os.Stat(failedFile(root)); err == nil && time.Since(fi.ModTime()) < 2*time.Minute {
		srv.Notify("error", "La actualización a Arca "+readFailed(root)+" no arrancó; se volvió a la versión "+version+
			" y no se volverá a ofrecer esa versión. Tus apps y datos no se tocaron.")
	}

	// Acceso directo de una app: se abre esa app y Arca no se muestra. Si falta el código o la
	// app, se sigue y se abre Arca para resolverlo.
	if *openFlag != "" {
		err := srv.Open(*openFlag)
		if err == nil {
			// La app ya está abierta. Sin mostrarse, Arca revisa si hay versión nueva y la deja
			// instalada para la próxima vez. El internet de pueblo es lento: hay tiempo de sobra.
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			srv.AutoUpdate(ctx)
			if newExe, v, ok := srv.DownloadSelf(ctx); ok && !devMode {
				silentSelfUpdate(logger, root, exe, newExe, v)
			}
			return
		}
		logger.Warn("no se pudo abrir desde el acceso directo", "app", *openFlag, "error", err)
		platform.Alert("Arca", err.Error()+"\n\nSe abrirá Arca para resolverlo.")
	}

	// Otra ventana de Arca ya abierta: se muestra esa.
	if url, ok := runningInstance(root); ok {
		_ = platform.OpenUI(url, platform.UIOptions{ProfileDir: filepath.Join(root, "navegador")})
		return
	}

	addr := *addrFlag
	if addr == "" {
		addr = fmt.Sprintf("127.0.0.1:%d", defaultPort)
	}
	// Solo este equipo: en otra interfaz cualquiera de la red podría falsear el Host, leer el
	// token de la página y mandar a instalar o abrir apps.
	if h, _, err := net.SplitHostPort(addr); err != nil || net.ParseIP(h) == nil || !net.ParseIP(h).IsLoopback() {
		fatal(logger, "La dirección de Arca debe ser de este equipo (127.0.0.1)", fmt.Errorf("-dir %q", addr))
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil && *addrFlag == "" {
		ln, err = net.Listen("tcp", "127.0.0.1:0") // puerto ocupado por otro programa
	}
	if err != nil {
		fatal(logger, "No se pudo abrir el puerto de Arca", err)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port)
	_ = os.WriteFile(instanceFile(root), []byte(url), 0o644)
	defer os.Remove(instanceFile(root))

	httpSrv := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute,
		WriteTimeout: time.Minute, IdleTimeout: 2 * time.Minute}
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()
	logger.Info("Arca escuchando", "url", url, "version", version, "datos", root)
	go srv.AutoUpdate(context.Background())

	if !*noUI && !*resume {
		if err := platform.OpenUI(url, platform.UIOptions{ProfileDir: filepath.Join(root, "navegador")}); err != nil {
			logger.Error("no se pudo abrir la ventana", "error", err)
		}
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
loop:
	for {
		select {
		case <-stop:
			break loop
		case err := <-serveErr:
			if !errors.Is(err, http.ErrServerClosed) {
				logger.Error("el servidor se detuvo", "error", err)
			}
			break loop
		case <-tick.C:
			if !*noUI && srv.Idle() > idleTimeout {
				logger.Info("la ventana se cerró; cerrando Arca")
				break loop
			}
		case newExe := <-restart:
			shutdown(httpSrv)
			os.Remove(instanceFile(root))
			restartInto(logger, root, exe, newExe, ln.Addr().String())
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	logger.Info("Arca cerrado")
}

// selfInstall deja una copia de arca.exe en la carpeta de Arca y un acceso directo a ella, para
// que los accesos directos de las apps no dependan de dónde se abrió Arca la primera vez (una
// USB, Descargas). Si la copia está en uso o es la misma, no se toca.
func selfInstall(root, exe string, logger *slog.Logger) string {
	if exe == "" || runtime.GOOS != "windows" {
		return exe
	}
	dst := filepath.Join(root, "arca.exe")
	if same, _ := filepath.Rel(dst, exe); same == "." {
		return exe
	}
	if sameFile(exe, dst) {
		return dst
	}
	if err := copyFile(exe, dst); err != nil {
		logger.Warn("no se pudo copiar arca.exe a su carpeta", "error", err)
		if _, statErr := os.Stat(dst); statErr != nil {
			return exe
		}
		return dst
	}
	// Solo al copiar (primera vez o versión nueva): PowerShell tarda y no hace falta en cada arranque.
	go func() {
		if err := platform.CreateShortcut("Arca", dst, "", dst, true); err != nil {
			logger.Warn("acceso directo de Arca", "error", err)
		}
	}()
	return dst
}

func sameFile(a, b string) bool {
	ha, err1 := fileHash(a)
	hb, err2 := fileHash(b)
	return err1 == nil && err2 == nil && ha == hb
}

func fileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// copyFile copia a un temporal y renombra: nunca deja un arca.exe a medias.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".nuevo"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// readFailed devuelve la versión que falló antes, si hay.
func readFailed(root string) string {
	b, err := os.ReadFile(failedFile(root))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func shutdown(s *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.Shutdown(ctx)
}

// restartInto cambia el ejecutable por la versión nueva y la arranca en la misma dirección, para
// que la ventana abierta se reconecte sola. Si la nueva no responde en 25 segundos, vuelve a la
// anterior y la arranca: el cliente nunca queda sin Arca.
func restartInto(logger *slog.Logger, root, exe, newExe, addr string) {
	args := selfupdate.RestartArgs(os.Args[1:], addr)
	if err := selfupdate.Swap(exe, newExe); err != nil {
		logger.Error("no se pudo cambiar arca.exe; sigue la versión actual", "error", err)
		startDetached(logger, exe, args)
		return
	}
	logger.Info("arrancando la versión nueva de Arca", "ejecutable", exe)
	cmd, err := startDetached(logger, exe, args)
	if err == nil {
		exited := make(chan struct{})
		go func() { _ = cmd.Wait(); close(exited) }()
		if waitHealthy(addr, version, 25*time.Second, exited) {
			logger.Info("Arca actualizado")
			return // la nueva queda corriendo por su cuenta
		}
		_ = cmd.Process.Kill()
	}
	logger.Error("la versión nueva no respondió; volviendo a la anterior", "error", err)
	// Se anota para no volver a ofrecer esa misma versión (si no, el cliente quedaría en un ciclo).
	_ = os.WriteFile(failedFile(root), []byte(newVersionOf(newExe)), 0o644)
	if rerr := selfupdate.Restore(exe); rerr != nil {
		logger.Error("no se pudo restaurar la versión anterior", "error", rerr)
		platform.Alert("Arca", "La actualización falló y no se pudo volver a la versión anterior.\n\n"+rerr.Error()+
			"\n\nLa copia anterior está en "+selfupdate.Backup(exe))
		return
	}
	startDetached(logger, exe, args)
}

func startDetached(logger *slog.Logger, exe string, args []string) (*exec.Cmd, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		logger.Error("no se pudo arrancar Arca", "error", err)
		return nil, err
	}
	return cmd, nil
}

// waitHealthy espera a que en addr responda un Arca de otra versión. Si el proceso nuevo se
// cierra antes (exited), falla de una vez en vez de esperar todo el plazo.
func waitHealthy(addr, old string, timeout time.Duration, exited <-chan struct{}) bool {
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return false
		default:
		}
		if resp, err := client.Get("http://" + addr + "/healthz"); err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
			resp.Body.Close()
			if v, ok := strings.CutPrefix(string(body), "arca ok "); ok && v != old {
				return true
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return false
}

// failedFile guarda la versión de Arca que no arrancó, para no ofrecerla otra vez.
// silentSelfUpdate cambia arca.exe por la versión nueva cuando Arca no tiene ventana (se abrió
// desde el acceso directo de una app, que ya quedó abierta). Antes de darlo por bueno, la
// versión nueva tiene que arrancar y decir su versión; si no, se vuelve a la anterior y esa
// versión no se vuelve a intentar.
func silentSelfUpdate(logger *slog.Logger, root, exe, newExe, newVersion string) {
	if err := selfupdate.Swap(exe, newExe); err != nil {
		logger.Warn("no se pudo cambiar arca.exe; sigue la versión actual", "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-version")
	out, err := cmd.Output()
	if err == nil && strings.TrimSpace(string(out)) == "Arca "+newVersion {
		logger.Info("Arca actualizado sin ventana", "de", version, "a", newVersion)
		_ = os.WriteFile(updatedFile(root), []byte(newVersion), 0o644)
		return
	}
	logger.Error("la versión nueva de Arca no arrancó; se vuelve a la anterior", "version", newVersion, "error", err, "salida", string(out))
	_ = os.WriteFile(failedFile(root), []byte(newVersion), 0o644)
	if rerr := selfupdate.Restore(exe); rerr != nil {
		logger.Error("no se pudo restaurar la versión anterior", "error", rerr)
	}
}

// updatedFile anota que Arca se actualizó sin ventana, para contarlo la próxima vez que se abra.
func updatedFile(root string) string { return filepath.Join(root, "actualizado.txt") }

func takeUpdated(root string) string {
	b, err := os.ReadFile(updatedFile(root))
	if err != nil {
		return ""
	}
	os.Remove(updatedFile(root))
	return strings.TrimSpace(string(b))
}

func failedFile(root string) string { return filepath.Join(root, "actualizacion-fallida.txt") }

// newVersionOf saca la versión de la ruta apps/arca/<versión>/arca.exe.
func newVersionOf(newExe string) string { return filepath.Base(filepath.Dir(newExe)) }

func instanceFile(root string) string { return filepath.Join(root, "instancia.txt") }

// runningInstance revisa si otra copia de Arca ya atiende con esta carpeta.
func runningInstance(root string) (string, bool) {
	b, err := os.ReadFile(instanceFile(root))
	if err != nil {
		return "", false
	}
	url := strings.TrimSpace(string(b))
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		return "", false
	}
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get(strings.TrimSuffix(url, "/") + "/healthz")
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	return url, resp.StatusCode == http.StatusOK && strings.HasPrefix(string(body), "arca ok")
}

// setupLogging escribe en registro/arca.log, rotando a arca.log.1 al pasar de 5 MB.
func setupLogging(root string) (*slog.Logger, func()) {
	dir := filepath.Join(root, "registro")
	_ = os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "arca.log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 5<<20 {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return slog.New(slog.NewTextHandler(os.Stderr, nil)), func() {}
	}
	var w io.Writer = f
	if fi, err := os.Stderr.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		w = io.MultiWriter(f, os.Stderr)
	}
	return slog.New(slog.NewTextHandler(w, nil)), func() { f.Close() }
}

func fatal(logger *slog.Logger, title string, err error) {
	if logger != nil {
		logger.Error(title, "error", err)
	}
	platform.Alert("Arca", title+":\n\n"+err.Error())
	os.Exit(1)
}
