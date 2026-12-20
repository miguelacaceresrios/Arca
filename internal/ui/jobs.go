package ui

import (
	"context"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/miguelacaceresrios/arca/internal/platform"
	"github.com/miguelacaceresrios/arca/internal/selfupdate"
)

// job es una instalación en curso o terminada.
type job struct {
	mu          sync.Mutex
	name        string
	version     string
	src         string
	done, total int64
	err         error
	end         time.Time
	cancel      context.CancelFunc
}

type jobView struct {
	Name, Version, Source, Err string
	Done, Total                int64
	Finished, OK               bool
}

func (j *job) view() jobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := jobView{Name: j.name, Version: j.version, Source: j.src, Done: j.done, Total: j.total, Finished: !j.end.IsZero()}
	if j.err != nil {
		v.Err = friendly(j.err)
	}
	v.OK = v.Finished && j.err == nil
	return v
}

func (j *job) finished() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return !j.end.IsZero()
}

func (s *Server) startJob(o offer) {
	ctx, cancel := context.WithCancel(context.Background())
	p, _ := o.App.Package()
	j := &job{name: o.App.Name, version: o.App.Version, src: o.Src.Name(), total: p.Size, cancel: cancel}
	s.mu.Lock()
	s.jobs[o.App.ID] = j
	s.mu.Unlock()
	s.log.Info("instalando", "app", o.App.ID, "version", o.App.Version, "fuente", o.Src.Name())
	go func() {
		defer cancel()
		err := s.mgr.Install(ctx, o.Src, o.App, func(done, total int64) {
			j.mu.Lock()
			j.done, j.total = done, total
			j.mu.Unlock()
		})
		if err == nil && s.cfg.Shortcuts && s.cfg.Exe != "" && o.App.ID != selfupdate.ID {
			exe := filepath.Join(s.mgr.VersionDir(o.App.ID, o.App.Version), filepath.FromSlash(p.Exec))
			if serr := platform.CreateShortcut(o.App.Name, s.cfg.Exe, "-abrir "+o.App.ID, exe, true); serr != nil {
				s.log.Warn("acceso directo", "app", o.App.ID, "error", serr) // no impide usar la app
			}
			if acc, saved := s.account(); saved {
				s.businessShortcut(acc)
			}
		}
		if err != nil {
			s.log.Error("instalación falló", "app", o.App.ID, "error", err)
		} else {
			s.log.Info("instalada", "app", o.App.ID, "version", o.App.Version)
		}
		j.mu.Lock()
		j.err, j.end = err, time.Now()
		j.mu.Unlock()
	}()
}

func (s *Server) jobPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	j := s.jobs[id]
	s.mu.Unlock()
	if j == nil {
		back(w, r, "/")
		return
	}
	v := j.view()
	if v.OK && id == selfupdate.ID {
		s.mu.Lock()
		delete(s.jobs, id)
		s.mu.Unlock()
		s.finishSelfUpdate(w)
		return
	}
	if v.OK {
		s.mu.Lock()
		delete(s.jobs, id)
		s.mu.Unlock()
		s.setFlash("ok", v.Name+" "+v.Version+" quedó instalada.")
		back(w, r, "/")
		return
	}
	data := map[string]any{"ID": id, "Job": v}
	if !v.Finished {
		data["Refresh"] = 1
	}
	s.render(w, "job", data)
}

func (s *Server) jobCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	j := s.jobs[id]
	if j != nil && j.finished() {
		delete(s.jobs, id) // "Cerrar" sobre una que falló
	}
	s.mu.Unlock()
	if j != nil && !j.finished() {
		j.cancel()
		for i := 0; i < 50 && !j.finished(); i++ {
			time.Sleep(20 * time.Millisecond)
		}
		s.mu.Lock()
		delete(s.jobs, id)
		s.mu.Unlock()
		s.setFlash("ok", "Instalación de "+j.view().Name+" cancelada.")
	}
	back(w, r, "/")
}
