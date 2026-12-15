package catalog_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/testkit"
)

func repo(t *testing.T) (*testkit.Repo, ed25519.PublicKey) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	r := testkit.NewRepo(t, priv)
	r.Add(t, catalog.App{ID: "cicada", Name: "Cicada", Description: "Música", Version: "1.0.0"}, "cicada.exe",
		testkit.Zip(t, map[string]string{"cicada.exe": "bin"}))
	return r, pub
}

func TestDirAndSignature(t *testing.T) {
	r, pub := repo(t)
	c, err := catalog.Load(context.Background(), catalog.Dir{Path: r.Dir}, pub)
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := c.Find("cicada"); !ok || a.Version != "1.0.0" {
		t.Fatalf("%+v", c)
	}
	// Otra llave, o un byte cambiado en el catálogo: se rechaza.
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := catalog.Load(context.Background(), catalog.Dir{Path: r.Dir}, other); err == nil {
		t.Fatal("otra llave")
	}
	p := filepath.Join(r.Dir, catalog.File)
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), "1.0.0", "9.0.0", 1)), 0o644)
	if _, err := catalog.Load(context.Background(), catalog.Dir{Path: r.Dir}, pub); err == nil || !strings.Contains(err.Error(), "firma") {
		t.Fatalf("catálogo alterado: %v", err)
	}
	// Una firma de catálogo no sirve sobre otros datos aunque sea de la misma llave.
	if _, err := catalog.Parse(pub, []byte(`{"v":1,"apps":[]}`), []byte(catalog.Sign(r.Priv, b)[:10])); err == nil {
		t.Fatal("firma ajena")
	}
	if dirs := catalog.FindDirs([]string{filepath.Dir(r.Dir), t.TempDir()}); len(dirs) != 0 {
		t.Fatal("no debía encontrar ArcaPaquetes")
	}
}

func TestFindDirs(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, catalog.USBDir), 0o755)
	os.WriteFile(filepath.Join(root, catalog.USBDir, catalog.File), []byte("{}"), 0o644)
	if d := catalog.FindDirs([]string{root, t.TempDir()}); len(d) != 1 || d[0].Path != filepath.Join(root, catalog.USBDir) {
		t.Fatalf("%+v", d)
	}
}

func TestValidate(t *testing.T) {
	good := catalog.Package{File: "x-1.zip", SHA256: strings.Repeat("a", 64), Size: 10, Exec: "bin/x.exe"}
	mk := func(mod func(*catalog.App)) *catalog.Catalog {
		a := catalog.App{ID: "x", Name: "X", Version: "1.2.3", Args: []string{"-datos", "{datos}"},
			Packages: map[string]catalog.Package{"windows-amd64": good}}
		mod(&a)
		return &catalog.Catalog{V: 1, Apps: []catalog.App{a}}
	}
	if err := mk(func(*catalog.App) {}).Validate(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(*catalog.App){
		"id":           func(a *catalog.App) { a.ID = "X Y" },
		"version":      func(a *catalog.App) { a.Version = "1.0-beta" },
		"placeholder":  func(a *catalog.App) { a.Args = []string{"{casa}"} },
		"sin paquetes": func(a *catalog.App) { a.Packages = nil },
		"http":         func(a *catalog.App) { p := good; p.URL = "http://x/y.zip"; a.Packages["windows-amd64"] = p },
		"archivo":      func(a *catalog.App) { p := good; p.File = "../x.zip"; a.Packages["windows-amd64"] = p },
		"exe salida":   func(a *catalog.App) { p := good; p.Exec = "../x.exe"; a.Packages["windows-amd64"] = p },
		"exe absoluto": func(a *catalog.App) { p := good; p.Exec = "C:/x.exe"; a.Packages["windows-amd64"] = p },
		"exe barra":    func(a *catalog.App) { p := good; p.Exec = `bin\x.exe`; a.Packages["windows-amd64"] = p },
		"hash":         func(a *catalog.App) { p := good; p.SHA256 = "abc"; a.Packages["windows-amd64"] = p },
		"tamaño":       func(a *catalog.App) { p := good; p.Size = 0; a.Packages["windows-amd64"] = p },
	}
	for name, mod := range bad {
		a := catalog.App{ID: "x", Name: "X", Version: "1.2.3", Packages: map[string]catalog.Package{"windows-amd64": good}}
		mod(&a)
		if err := (&catalog.Catalog{V: 1, Apps: []catalog.App{a}}).Validate(); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
	}
	dup := mk(func(*catalog.App) {})
	dup.Apps = append(dup.Apps, dup.Apps[0])
	if err := dup.Validate(); err == nil {
		t.Error("repetida")
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"1.2.10", "1.2.9", 1}, {"1.0", "1.0.0", 0}, {"0.9", "1", -1}, {"2", "1.99.99", 1}} {
		if got := catalog.CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("%s vs %s = %d", c.a, c.b, got)
		}
	}
}

func TestHTTP(t *testing.T) {
	r, pub := repo(t)
	ts := httptest.NewServer(http.FileServer(http.Dir(r.Dir)))
	defer ts.Close()
	src := catalog.NewHTTP(ts.URL + "/" + catalog.File)
	c, err := catalog.Load(context.Background(), src, pub)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := c.Find("cicada")
	p, _ := a.Package()
	rc, err := src.Open(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if int64(len(b)) != p.Size {
		t.Fatal("tamaño")
	}
	// Solo https fuera del propio equipo.
	if _, _, err := catalog.NewHTTP("http://example.com/catalogo.json").Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "no segura") {
		t.Fatalf("http externo: %v", err)
	}
	if _, _, err := catalog.NewHTTP(ts.URL + "/no-existe/" + catalog.File).Fetch(context.Background()); err == nil {
		t.Fatal("404")
	}
}

func TestContactAndBusinessFields(t *testing.T) {
	base := func() catalog.Catalog {
		return catalog.Catalog{V: 1, Apps: []catalog.App{{ID: "atta-drogueria", Name: "Atta Droguería", Version: "1.0.0", Icon: "drogueria",
			Business: "Droguerías", Features: []string{"Lotes con vencimiento"},
			Packages: map[string]catalog.Package{"windows-amd64": {File: "a.zip", SHA256: strings.Repeat("a", 64), Size: 10, Exec: "a.exe"}}}}}
	}
	c := base()
	c.Contact = &catalog.Contact{Name: "Isometrical", WhatsApp: "573001234567", Email: "ventas@ejemplo.com", Payment: "Transferencia o Nequi."}
	if err := c.Validate(); err != nil {
		t.Fatalf("válido: %v", err)
	}
	for name, mut := range map[string]func(*catalog.Catalog){
		"whatsapp con +":    func(c *catalog.Catalog) { c.Contact = &catalog.Contact{WhatsApp: "+57 300"} },
		"correo sin arroba": func(c *catalog.Catalog) { c.Contact = &catalog.Contact{Email: "ventas"} },
		"ícono desconocido": func(c *catalog.Catalog) { c.Apps[0].Icon = "nave" },
		"cinco puntos":      func(c *catalog.Catalog) { c.Apps[0].Features = []string{"a", "b", "c", "d", "e"} },
		"punto vacío":       func(c *catalog.Catalog) { c.Apps[0].Features = []string{" "} },
	} {
		c := base()
		mut(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
	}
}
