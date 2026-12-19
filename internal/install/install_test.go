package install

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/testkit"
)

func setup(t *testing.T) (*Manager, *testkit.Repo, ed25519.PublicKey) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	return New(t.TempDir()), testkit.NewRepo(t, priv), pub
}

func load(t *testing.T, r *testkit.Repo, pub ed25519.PublicKey, id string) catalog.App {
	t.Helper()
	c, err := catalog.Load(context.Background(), catalog.Dir{Path: r.Dir}, pub)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := c.Find(id)
	if !ok {
		t.Fatalf("no está %s", id)
	}
	return a
}

func TestInstallUpdateUninstall(t *testing.T) {
	m, r, pub := setup(t)
	src := catalog.Dir{Path: r.Dir}
	app := catalog.App{ID: "atta-ferreteria", Name: "Atta Ferretería", Version: "1.0.0", Paid: true,
		Args: []string{"-datos", "{datos}", "-licencias", "{licencias}", "-x={app}"}}
	r.Add(t, app, "bin/atta.exe", testkit.Zip(t, map[string]string{"bin/atta.exe": "v1", "LEEME.txt": "hola"}))

	var last int64
	if err := m.Install(context.Background(), src, load(t, r, pub, app.ID), func(d, _ int64) { last = d }); err != nil {
		t.Fatal(err)
	}
	if last == 0 {
		t.Fatal("no reportó avance")
	}
	got, _ := m.List()
	if got[app.ID].Version != "1.0.0" || !got[app.ID].Paid || got[app.ID].Source != src.Name() {
		t.Fatalf("%+v", got)
	}
	cmd, err := m.Command(app.ID, "/ruta/licencias.txt")
	if err != nil {
		t.Fatal(err)
	}
	wantData := m.DataDir(app.ID)
	if strings.Join(cmd.Args[1:], " ") != "-datos "+wantData+" -licencias /ruta/licencias.txt -x="+m.VersionDir(app.ID, "1.0.0") {
		t.Fatalf("args: %q", cmd.Args)
	}
	os.WriteFile(filepath.Join(wantData, "atta.db"), []byte("datos del negocio"), 0o600)

	// Actualizar: 1.1.0 queda vigente y la 1.0.0 se conserva como anterior.
	app.Version = "1.1.0"
	r.Add(t, app, "bin/atta.exe", testkit.Zip(t, map[string]string{"bin/atta.exe": "v2"}))
	if err := m.Install(context.Background(), src, load(t, r, pub, app.ID), nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(m.VersionDir(app.ID, "1.1.0"), "bin", "atta.exe"))
	if string(b) != "v2" {
		t.Fatal("no quedó la versión nueva")
	}
	if _, err := os.Stat(m.VersionDir(app.ID, "1.0.0")); err != nil {
		t.Fatal("debía conservar la versión anterior")
	}
	// Una tercera versión borra la más vieja.
	app.Version = "1.2.0"
	r.Add(t, app, "bin/atta.exe", testkit.Zip(t, map[string]string{"bin/atta.exe": "v3"}))
	if err := m.Install(context.Background(), src, load(t, r, pub, app.ID), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.VersionDir(app.ID, "1.0.0")); !os.IsNotExist(err) {
		t.Fatal("debía borrar la 1.0.0")
	}

	// Nunca bajar de versión (una USB vieja).
	old := testkit.NewRepo(t, r.Priv)
	app.Version = "1.1.5"
	old.Add(t, app, "bin/atta.exe", testkit.Zip(t, map[string]string{"bin/atta.exe": "vieja"}))
	if err := m.Install(context.Background(), catalog.Dir{Path: old.Dir}, load(t, old, pub, app.ID), nil); err == nil || !strings.Contains(err.Error(), "más nueva") {
		t.Fatalf("downgrade: %v", err)
	}
	// Reparar la misma versión sí se puede.
	if err := m.Install(context.Background(), src, load(t, r, pub, app.ID), nil); err != nil {
		t.Fatalf("reparar: %v", err)
	}

	if err := m.Uninstall(app.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.List(); len(got) != 0 {
		t.Fatal("sigue instalada")
	}
	if _, err := os.Stat(filepath.Join(m.Root, "apps", app.ID)); !os.IsNotExist(err) {
		t.Fatal("quedaron archivos")
	}
	if b, _ := os.ReadFile(filepath.Join(wantData, "atta.db")); string(b) != "datos del negocio" {
		t.Fatal("desinstalar NO debe borrar los datos")
	}
	if err := m.Uninstall(app.ID); err == nil {
		t.Fatal("ya no está instalada")
	}
}

func TestRejectsTamperedAndMalicious(t *testing.T) {
	m, r, pub := setup(t)
	src := catalog.Dir{Path: r.Dir}
	app := catalog.App{ID: "cicada", Name: "Cicada", Version: "1.0.0"}
	r.Add(t, app, "cicada.exe", testkit.Zip(t, map[string]string{"cicada.exe": "x"}))
	a := load(t, r, pub, "cicada")

	// El .zip cambiado en la USB después de firmar el catálogo.
	p, _ := a.Package()
	zp := filepath.Join(r.Dir, p.File)
	b, _ := os.ReadFile(zp)
	b[len(b)-30] ^= 0xff
	os.WriteFile(zp, b, 0o644)
	if err := m.Install(context.Background(), src, a, nil); err == nil || !strings.Contains(err.Error(), "alterado") {
		t.Fatalf("alterado: %v", err)
	}
	// Truncado (USB retirada a mitad de copia).
	os.WriteFile(zp, b[:len(b)/2], 0o644)
	if err := m.Install(context.Background(), src, a, nil); err == nil || !strings.Contains(err.Error(), "completo") {
		t.Fatalf("truncado: %v", err)
	}
	if got, _ := m.List(); len(got) != 0 {
		t.Fatal("no debía quedar instalada")
	}

	// Paquetes firmados pero malformados: rutas que se salen, sin el ejecutable.
	for name, files := range map[string]map[string]string{
		"zip slip":  {"../../fuera.txt": "x", "cicada.exe": "x"},
		"absoluta":  {"/etc/fuera": "x", "cicada.exe": "x"},
		"unidad":    {"C:/fuera": "x", "cicada.exe": "x"},
		"invertida": {`..\fuera`: "x", "cicada.exe": "x"},
		"sin exe":   {"otro.exe": "x"},
	} {
		app.Version = "1.0.1"
		r.Add(t, app, "cicada.exe", testkit.Zip(t, files))
		if err := m.Install(context.Background(), src, load(t, r, pub, "cicada"), nil); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(m.Root), "fuera.txt")); err == nil {
		t.Fatal("zip slip escribió fuera")
	}
	m.Cleanup()
	entries, _ := os.ReadDir(filepath.Join(m.Root, "apps", "cicada"))
	if len(entries) != 0 {
		t.Fatalf("quedaron restos: %v", entries)
	}
}

func TestCancel(t *testing.T) {
	m, r, pub := setup(t)
	app := catalog.App{ID: "cicada", Name: "Cicada", Version: "1.0.0"}
	r.Add(t, app, "cicada.exe", testkit.Zip(t, map[string]string{"cicada.exe": strings.Repeat("x", 1<<20)}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.Install(ctx, catalog.Dir{Path: r.Dir}, load(t, r, pub, "cicada"), nil); err == nil {
		t.Fatal("debía cancelarse")
	}
	if _, err := m.Command("cicada", ""); err == nil {
		t.Fatal("no está instalada")
	}
}

func TestSafeName(t *testing.T) {
	for _, ok := range []string{"a.exe", "bin/a.exe", "a/./b"} {
		if _, err := safeName(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "..", "../a", "a/../../b", "/a", "C:/a", `a\b`, "a\x00b", "."} {
		if _, err := safeName(bad); err == nil {
			t.Errorf("%q debía fallar", bad)
		}
	}
}

// Atta Ferretería pasó a llamarse Camponotus (0.4.0): mismo id, otro nombre y otro .exe. La
// actualización debe abrir el .exe nuevo con los mismos datos.
func TestUpdateRenamedProgramKeepsData(t *testing.T) {
	m, r, pub := setup(t)
	src := catalog.Dir{Path: r.Dir}
	app := catalog.App{ID: "atta-ferreteria", Name: "Atta Ferretería", Version: "0.3.9", Paid: true,
		Args: []string{"-datos", "{datos}", "-edicion", "ferreteria"}}
	r.Add(t, app, "atta.exe", testkit.Zip(t, map[string]string{"atta.exe": "atta"}))
	if err := m.Install(context.Background(), src, load(t, r, pub, app.ID), nil); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(m.DataDir(app.ID), 0o755)
	os.WriteFile(filepath.Join(m.DataDir(app.ID), "atta.db"), []byte("ventas del cliente"), 0o600)

	app.Name, app.Version = "Camponotus Ferretería", "0.4.0"
	r.Add(t, app, "camponotus.exe", testkit.Zip(t, map[string]string{"camponotus.exe": "camponotus"}))
	if err := m.Install(context.Background(), src, load(t, r, pub, app.ID), nil); err != nil {
		t.Fatal(err)
	}
	got, _ := m.List()
	if a := got[app.ID]; a.Exec != "camponotus.exe" || a.Name != "Camponotus Ferretería" || a.Version != "0.4.0" {
		t.Fatalf("quedó %+v", a)
	}
	cmd, err := m.Command(app.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(cmd.Path) != "camponotus.exe" || cmd.Args[2] != m.DataDir(app.ID) {
		t.Fatalf("abre %s %q", cmd.Path, cmd.Args)
	}
	if b, _ := os.ReadFile(filepath.Join(m.DataDir(app.ID), "atta.db")); string(b) != "ventas del cliente" {
		t.Fatal("la actualización tocó los datos")
	}
}
