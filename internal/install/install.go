// Package install instala, actualiza, abre y desinstala las apps del catálogo.
//
// Cada versión se instala en su propia carpeta (apps/<id>/<versión>) y solo al final, ya
// verificada y descomprimida, pasa a ser la vigente: una instalación que se corta (luz, USB
// retirada, internet caído) deja la versión anterior funcionando. Los datos de cada app viven
// aparte (datos/<id>) y nunca se borran al actualizar o desinstalar.
package install

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miguelacaceresrios/arca/internal/catalog"
)

// Límites contra paquetes malformados (aunque estén firmados, mejor no confiar a ciegas).
const (
	maxFiles        = 20000
	maxUnzippedSize = 4 << 30
)

// Installed es una app instalada.
type Installed struct {
	ID          string   `json:"id"`
	Name        string   `json:"nombre"`
	Version     string   `json:"version"`
	Exec        string   `json:"ejecutable"`
	Args        []string `json:"argumentos,omitempty"`
	Paid        bool     `json:"pago"`
	InstalledAt string   `json:"instalada"`
	Source      string   `json:"origen"`
}

// Manager administra la carpeta de Arca.
type Manager struct {
	Root string // %LOCALAPPDATA%\Arca
	Now  func() time.Time

	mu   sync.Mutex
	busy map[string]bool // apps con una instalación en curso
}

// New crea el administrador sobre una carpeta.
func New(root string) *Manager { return &Manager{Root: root, Now: time.Now, busy: map[string]bool{}} }

func (m *Manager) appsDir() string         { return filepath.Join(m.Root, "apps") }
func (m *Manager) stateFile() string       { return filepath.Join(m.Root, "instaladas.json") }
func (m *Manager) appDir(id string) string { return filepath.Join(m.appsDir(), id) }

// DataDir es la carpeta de datos de una app.
func (m *Manager) DataDir(id string) string { return filepath.Join(m.Root, "datos", id) }

// VersionDir es la carpeta de una versión instalada.
func (m *Manager) VersionDir(id, version string) string { return filepath.Join(m.appDir(id), version) }

// List devuelve las apps instaladas.
func (m *Manager) List() (map[string]Installed, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.load()
}

func (m *Manager) load() (map[string]Installed, error) {
	out := map[string]Installed{}
	b, err := os.ReadFile(m.stateFile())
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Installed
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("el registro de apps instaladas está dañado: %w", err)
	}
	for _, a := range list {
		out[a.ID] = a
	}
	return out, nil
}

func (m *Manager) save(apps map[string]Installed) error {
	list := make([]Installed, 0, len(apps))
	for _, a := range apps {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(m.stateFile(), b)
}

// ErrBusy indica que ya hay una instalación de esa app en curso.
var ErrBusy = errors.New("esa app ya se está instalando")

// Install baja (o copia de la USB), verifica e instala una app del catálogo. Se puede reinstalar
// la misma versión (reparar), pero nunca bajar a una anterior.
func (m *Manager) Install(ctx context.Context, src catalog.Source, app catalog.App, progress func(done, total int64)) error {
	pkg, ok := app.Package()
	if !ok {
		return fmt.Errorf("%s no está disponible para este equipo (%s)", app.Name, catalog.Platform())
	}
	m.mu.Lock()
	if m.busy[app.ID] {
		m.mu.Unlock()
		return ErrBusy
	}
	apps, err := m.load()
	if err == nil {
		if cur, ok := apps[app.ID]; ok && catalog.CompareVersions(app.Version, cur.Version) < 0 {
			err = fmt.Errorf("ya tienes %s %s, más nueva que la %s de %s", app.Name, cur.Version, app.Version, src.Name())
		}
	}
	if err != nil {
		m.mu.Unlock()
		return err
	}
	m.busy[app.ID] = true
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(m.busy, app.ID); m.mu.Unlock() }()

	zipPath, err := m.download(ctx, src, pkg, progress)
	if err != nil {
		return err
	}
	defer os.Remove(zipPath)

	if err := os.MkdirAll(m.appDir(app.ID), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(m.appDir(app.ID), ".nueva-"+randHex())
	defer os.RemoveAll(tmp)
	if err := extract(zipPath, tmp); err != nil {
		return fmt.Errorf("no se pudo descomprimir %s: %w", pkg.File, err)
	}
	if fi, err := os.Stat(filepath.Join(tmp, filepath.FromSlash(pkg.Exec))); err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("el paquete no trae %s", pkg.Exec)
	}

	final := m.VersionDir(app.ID, app.Version)
	if _, err := os.Stat(final); err == nil { // reparar: se aparta la copia actual
		old := filepath.Join(m.appDir(app.ID), ".vieja-"+randHex())
		if err := os.Rename(final, old); err != nil {
			return fmt.Errorf("cierra %s antes de repararla: %w", app.Name, err)
		}
		defer os.RemoveAll(old)
	}
	if err := os.Rename(tmp, final); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	apps, err = m.load()
	if err != nil {
		return err
	}
	prev := apps[app.ID].Version
	apps[app.ID] = Installed{ID: app.ID, Name: app.Name, Version: app.Version, Exec: pkg.Exec, Args: app.Args,
		Paid: app.Paid, InstalledAt: m.Now().Format(time.RFC3339), Source: src.Name()}
	if err := m.save(apps); err != nil {
		return err
	}
	m.prune(app.ID, app.Version, prev)
	return nil
}

// prune borra las versiones viejas; conserva la actual y la anterior (por si hay que volver).
// Si una está en uso (Windows no deja borrar un programa abierto) se intenta la próxima vez.
func (m *Manager) prune(id string, keep ...string) {
	entries, err := os.ReadDir(m.appDir(id))
	if err != nil {
		return
	}
	for _, e := range entries {
		n := e.Name()
		if n == keep[0] || (len(keep) > 1 && n == keep[1] && keep[1] != "") {
			continue
		}
		_ = os.RemoveAll(filepath.Join(m.appDir(id), n))
	}
}

// download copia el paquete a un archivo temporal verificando tamaño y SHA-256.
func (m *Manager) download(ctx context.Context, src catalog.Source, pkg catalog.Package, progress func(done, total int64)) (string, error) {
	dir := filepath.Join(m.Root, "descargas")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	in, err := src.Open(ctx, pkg)
	if err != nil {
		return "", fmt.Errorf("no se pudo abrir %s: %w", pkg.File, err)
	}
	defer in.Close()
	f, err := os.CreateTemp(dir, "*.zip")
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	h := sha256.New()
	w := io.MultiWriter(f, h, &counter{total: pkg.Size, fn: progress})
	n, err := io.Copy(w, &ctxReader{ctx: ctx, r: io.LimitReader(in, pkg.Size+1)})
	if err != nil {
		if ctx.Err() != nil {
			return "", errors.New("instalación cancelada")
		}
		return "", fmt.Errorf("la descarga se cortó: %w", err)
	}
	if n != pkg.Size {
		return "", fmt.Errorf("el paquete no está completo (%d de %d bytes)", n, pkg.Size)
	}
	if hex.EncodeToString(h.Sum(nil)) != pkg.SHA256 {
		return "", errors.New("el paquete no coincide con el catálogo (está dañado o fue alterado); no se instaló")
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	ok = true
	return f.Name(), nil
}

type counter struct {
	done, total int64
	fn          func(done, total int64)
	last        time.Time
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.fn != nil && (time.Since(c.last) > 200*time.Millisecond || c.done >= c.total) {
		c.last = time.Now()
		c.fn(c.done, c.total)
	}
	return len(p), nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// safeName valida una ruta dentro del .zip: relativa, sin "..", sin unidad ni barras invertidas.
func safeName(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\\:\x00") || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("ruta no permitida en el paquete: %q", name)
	}
	clean := path.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, "../") || clean == "." {
		return "", fmt.Errorf("ruta no permitida en el paquete: %q", name)
	}
	return clean, nil
}

// extract descomprime el .zip en dst rechazando rutas que se salgan, enlaces y tamaños absurdos.
func extract(zipPath, dst string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	if len(r.File) > maxFiles {
		return errors.New("el paquete tiene demasiados archivos")
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	var total uint64
	for _, zf := range r.File {
		name, err := safeName(zf.Name)
		if err != nil {
			return err
		}
		mode := zf.Mode()
		target := filepath.Join(dst, filepath.FromSlash(name))
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		case !mode.IsRegular():
			return fmt.Errorf("el paquete trae un archivo especial (enlace o dispositivo): %s", zf.Name)
		}
		total += zf.UncompressedSize64
		if total > maxUnzippedSize {
			return errors.New("el paquete descomprimido es demasiado grande")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := extractFile(zf, target); err != nil {
			return err
		}
	}
	return nil
}

func extractFile(zf *zip.File, target string) error {
	rc, err := zf.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	perm := os.FileMode(0o644)
	if runtime.GOOS != "windows" && zf.Mode()&0o111 != 0 {
		perm = 0o755
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err // O_EXCL: dos entradas con el mismo nombre no se pisan en silencio
	}
	// El tamaño declarado puede mentir: se corta en el declarado y se exige que coincida.
	n, err := io.Copy(f, io.LimitReader(rc, int64(zf.UncompressedSize64)+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && uint64(n) != zf.UncompressedSize64 {
		err = fmt.Errorf("%s no tiene el tamaño declarado", zf.Name)
	}
	return err
}

// Uninstall quita los archivos de la app. Sus datos (datos/<id>) se conservan.
func (m *Manager) Uninstall(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy[id] {
		return ErrBusy
	}
	apps, err := m.load()
	if err != nil {
		return err
	}
	a, ok := apps[id]
	if !ok {
		return errors.New("esa app no está instalada")
	}
	// Primero se aparta la carpeta: si la app está abierta, Windows no deja y no se toca nada.
	trash := filepath.Join(m.appsDir(), ".borrar-"+id+"-"+randHex())
	if err := os.Rename(m.appDir(id), trash); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cierra %s antes de desinstalarla", a.Name)
	}
	delete(apps, id)
	if err := m.save(apps); err != nil {
		return err
	}
	_ = os.RemoveAll(trash)
	return nil
}

// Cleanup borra restos de instalaciones cortadas y desinstalaciones que no se pudieron terminar.
func (m *Manager) Cleanup() {
	_ = os.RemoveAll(filepath.Join(m.Root, "descargas"))
	entries, _ := os.ReadDir(m.appsDir())
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".borrar-") {
			_ = os.RemoveAll(filepath.Join(m.appsDir(), e.Name()))
			continue
		}
		sub, _ := os.ReadDir(m.appDir(e.Name()))
		for _, s := range sub {
			if strings.HasPrefix(s.Name(), ".") {
				_ = os.RemoveAll(filepath.Join(m.appDir(e.Name()), s.Name()))
			}
		}
	}
}

// Command arma el comando para abrir una app instalada.
func (m *Manager) Command(id, licensesFile string) (*exec.Cmd, error) {
	apps, err := m.List()
	if err != nil {
		return nil, err
	}
	a, ok := apps[id]
	if !ok {
		return nil, errors.New("esa app no está instalada")
	}
	dir := m.VersionDir(id, a.Version)
	exe := filepath.Join(dir, filepath.FromSlash(a.Exec))
	if _, err := os.Stat(exe); err != nil {
		return nil, fmt.Errorf("faltan archivos de %s; reinstálala", a.Name)
	}
	data := m.DataDir(id)
	if err := os.MkdirAll(data, 0o755); err != nil {
		return nil, err
	}
	r := strings.NewReplacer(catalog.PhData, data, catalog.PhLicenses, licensesFile, catalog.PhApp, dir)
	args := make([]string, len(a.Args))
	for i, s := range a.Args {
		args[i] = r.Replace(s)
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	return cmd, nil
}

func randHex() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
