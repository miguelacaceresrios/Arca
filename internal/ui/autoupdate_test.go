package ui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/testkit"
)

func TestAutoUpdateInstallsNewVersionAndLeavesNews(t *testing.T) {
	e := newEnv(t, "")
	app := catalog.App{ID: "cicada", Name: "Cicada", Version: "1.0.0"}
	e.repo.Add(t, app, "cicada.exe", testkit.Zip(t, map[string]string{"cicada.exe": "v1"}))
	e.srv.Refresh(context.Background())
	e.post("/instalar/cicada", nil)
	if v := e.waitJob("cicada"); v.Err != "" {
		t.Fatal(v.Err)
	}

	// Sin versión nueva no pasa nada.
	if got := e.srv.AutoUpdate(context.Background()); len(got) != 0 {
		t.Fatalf("actualizó sin versión nueva: %v", got)
	}

	e.repo.Cat.Contact = &catalog.Contact{WhatsApp: "573001234567"}
	app.Version, app.Notes = "1.1.0", "Logo en la tirilla."
	// Por etapas y sin que le toque a este equipo: no se instala sola.
	app.Gradual = &catalog.Gradual{Percent: 0}
	e.repo.Add(t, app, "cicada.exe", testkit.Zip(t, map[string]string{"cicada.exe": "v2"}))
	if got := e.srv.AutoUpdate(context.Background()); len(got) != 0 {
		t.Fatalf("se instaló sola una versión que todavía no le tocaba: %v", got)
	}
	// Cliente de confianza: le llega primero.
	app.Gradual = &catalog.Gradual{Percent: 0, Machines: []string{machine}}
	e.repo.Add(t, app, "cicada.exe", testkit.Zip(t, map[string]string{"cicada.exe": "v2"}))
	if got := e.srv.AutoUpdate(context.Background()); len(got) != 1 || got[0] != "cicada" {
		t.Fatalf("actualizadas = %v", got)
	}
	apps, _ := e.srv.mgr.List()
	if apps["cicada"].Version != "1.1.0" {
		t.Fatalf("versión instalada = %s", apps["cicada"].Version)
	}
	// La anterior se conserva por si hay que volver.
	if _, err := os.Stat(e.srv.mgr.VersionDir("cicada", "1.0.0")); err != nil {
		t.Fatal("se borró la versión anterior")
	}

	raw, err := os.ReadFile(filepath.Join(e.srv.mgr.DataDir("cicada"), AppInfoFile))
	if err != nil {
		t.Fatal(err)
	}
	var ai AppInfo
	if err := json.Unmarshal(raw, &ai); err != nil {
		t.Fatal(err)
	}
	if ai.News == nil || ai.News.Version != "1.1.0" || ai.News.Notes != "Logo en la tirilla." {
		t.Fatalf("novedades = %+v", ai.News)
	}
	if ai.Support == nil || ai.Support.WhatsApp != "573001234567" {
		t.Fatalf("soporte = %+v", ai.Support)
	}

	// Con otro Arca ya actualizando, este no se mete.
	unlock, ok := e.srv.updateLock()
	if !ok {
		t.Fatal("no tomó el candado")
	}
	defer unlock()
	if _, ok := e.srv.updateLock(); ok {
		t.Fatal("dos Arca actualizando a la vez")
	}
}
