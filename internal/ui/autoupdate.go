package ui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/selfupdate"
)

// AppInfoFile es el archivo que Arca deja en la carpeta de datos de cada app con lo que la app
// no puede saber sola: a quién pedir ayuda y qué trajo la última actualización.
const AppInfoFile = "arca.json"

// AppInfo es el contenido de AppInfoFile.
type AppInfo struct {
	Support *catalog.Contact `json:"soporte,omitempty"`
	News    *AppNews         `json:"novedades,omitempty"`
}

// AppNews describe la versión que Arca acaba de instalar.
type AppNews struct {
	Version string `json:"version"`
	Notes   string `json:"notas,omitempty"`
	At      string `json:"fecha"`
}

// updateLockTTL: un candado más viejo que esto es de un Arca que se cerró a la fuerza.
const updateLockTTL = 30 * time.Minute

// AutoUpdate busca el catálogo e instala, sin preguntar, la versión nueva de cada app
// instalada. La versión nueva queda en su propia carpeta: la que esté abierta sigue igual y la
// próxima vez que se abra ya es la nueva. La anterior se conserva por si hay que volver.
// Devuelve las apps actualizadas.
func (s *Server) AutoUpdate(ctx context.Context) []string {
	unlock, ok := s.updateLock()
	if !ok {
		return nil // otro Arca (otro acceso directo) ya está en esto
	}
	defer unlock()

	s.Refresh(ctx)
	apps, err := s.mgr.List()
	if err != nil {
		s.log.Warn("actualización automática: no se pudo leer lo instalado", "error", err)
		return nil
	}
	s.mu.Lock()
	offers, contact := s.offers, s.contact
	s.mu.Unlock()

	var done []string
	for id, a := range apps {
		if id == selfupdate.ID {
			continue // Arca se cambia a sí mismo aparte (SelfUpdateFiles)
		}
		s.writeAppInfo(id, func(ai *AppInfo) {
			if contact != nil {
				ai.Support = contact
			}
		})
		o, ok := offers[id]
		if !ok || catalog.CompareVersions(o.App.Version, a.Version) <= 0 {
			continue
		}
		if a.Paid && !s.entitled(id) {
			continue // sin código vigente no se abre; ya la actualizará cuando lo tenga
		}
		if !o.App.AutoFor(s.cfg.Machine) {
			s.log.Info("versión nueva en etapas; a este equipo todavía no le toca", "app", id, "version", o.App.Version)
			continue
		}
		if ctx.Err() != nil {
			break
		}
		if err := s.mgr.Install(ctx, o.Src, o.App, nil); err != nil {
			s.log.Warn("actualización automática falló", "app", id, "version", o.App.Version, "error", err)
			continue
		}
		s.log.Info("app actualizada sola", "app", id, "de", a.Version, "a", o.App.Version)
		s.writeAppInfo(id, func(ai *AppInfo) {
			ai.News = &AppNews{Version: o.App.Version, Notes: o.App.Notes, At: s.cfg.Now().Format(time.RFC3339)}
		})
		done = append(done, id)
	}
	return done
}

// updateLock evita que dos Arca (dos accesos directos abiertos seguidos) instalen a la vez.
func (s *Server) updateLock() (func(), bool) {
	p := filepath.Join(s.cfg.Root, "actualizando.lock")
	for i := 0; i < 2; i++ {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Close()
			return func() { os.Remove(p) }, true
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, false
		}
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > updateLockTTL {
			os.Remove(p)
			continue
		}
		return nil, false
	}
	return nil, false
}

// writeAppInfo actualiza AppInfoFile de una app; si no cambió nada, no escribe.
func (s *Server) writeAppInfo(id string, change func(*AppInfo)) {
	dir := s.mgr.DataDir(id)
	p := filepath.Join(dir, AppInfoFile)
	var ai AppInfo
	old, _ := os.ReadFile(p)
	if len(old) > 0 {
		_ = json.Unmarshal(old, &ai)
	}
	change(&ai)
	data, err := json.MarshalIndent(ai, "", "  ")
	if err != nil || string(data) == string(old) {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		s.log.Warn("no se pudo escribir la información para la app", "app", id, "error", err)
	}
}

// DownloadSelf baja la versión nueva de Arca, si el catálogo (ya revisado) trae una, y devuelve
// la ruta de su ejecutable y su versión. No cambia el Arca que corre: eso lo hace main al salir.
func (s *Server) DownloadSelf(ctx context.Context) (exe, version string, ok bool) {
	o, ok := s.selfOffer()
	if !ok || !o.App.AutoFor(s.cfg.Machine) {
		return "", "", false
	}
	if err := s.mgr.Install(ctx, o.Src, o.App, nil); err != nil {
		s.log.Warn("no se pudo bajar la versión nueva de Arca", "version", o.App.Version, "error", err)
		return "", "", false
	}
	pkg, _ := o.App.Package()
	return filepath.Join(s.mgr.VersionDir(o.App.ID, o.App.Version), filepath.FromSlash(pkg.Exec)), o.App.Version, true
}
