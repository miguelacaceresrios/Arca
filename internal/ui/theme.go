package ui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Tema de la ventana: claro (el de siempre), oscuro o como lo tenga Windows. Se guarda en la
// carpeta de Arca y no en el navegador, porque el puerto de la ventana cambia entre aperturas.
var themes = []struct{ ID, Name, Sub string }{
	{"claro", "Claro", "Papel y tinta, el de siempre"},
	{"oscuro", "Oscuro", "Descansa la vista de noche"},
	{"sistema", "Como Windows", "Cambia solo con tu equipo"},
}

func (s *Server) themePath() string { return filepath.Join(s.cfg.Root, "tema.txt") }

// theme devuelve el tema elegido; "claro" si no hay o si el archivo trae algo raro.
func (s *Server) theme() string {
	b, err := os.ReadFile(s.themePath())
	if err != nil {
		return "claro"
	}
	t := strings.TrimSpace(string(b))
	for _, th := range themes {
		if th.ID == t {
			return t
		}
	}
	return "claro"
}

func (s *Server) themeSave(w http.ResponseWriter, r *http.Request) {
	t := r.FormValue("tema")
	ok := false
	for _, th := range themes {
		ok = ok || th.ID == t
	}
	if !ok {
		http.Error(w, "tema desconocido", http.StatusBadRequest)
		return
	}
	if err := writeFileAtomic(s.themePath(), []byte(t+"\n")); err != nil {
		s.setFlash("error", "No se pudo guardar el tema: "+friendly(err))
	}
	back(w, r, "/ajustes")
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
