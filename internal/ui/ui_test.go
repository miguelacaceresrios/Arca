package ui

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/license"
	"github.com/miguelacaceresrios/arca/internal/testkit"
)

const machine = "DD6C-A481-17F7-85F1"

type env struct {
	t        *testing.T
	srv      *Server
	ts       *httptest.Server
	priv     ed25519.PrivateKey
	usb      string // raíz de la "memoria USB"
	repo     *testkit.Repo
	launched []*exec.Cmd
}

func newEnv(t *testing.T, catalogURL string) *env {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	e := &env{t: t, priv: priv, usb: t.TempDir()}
	e.repo = testkit.NewRepo(t, priv)
	e.repo.Dir = filepath.Join(e.usb, catalog.USBDir)
	os.MkdirAll(e.repo.Dir, 0o755)
	srv, err := New(Config{Version: "test", Root: t.TempDir(), Machine: machine, PublicKey: pub, CatalogURL: catalogURL,
		Roots:  func() []string { return []string{e.usb} },
		Launch: func(c *exec.Cmd) error { e.launched = append(e.launched, c); return nil }})
	if err != nil {
		t.Fatal(err)
	}
	e.srv = srv
	e.ts = httptest.NewServer(srv)
	t.Cleanup(e.ts.Close)
	return e
}

func (e *env) client() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (e *env) get(path string) (int, string) {
	e.t.Helper()
	resp, err := e.client().Get(e.ts.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// post envía un formulario con el token y sigue la redirección.
func (e *env) post(path string, form url.Values) string {
	e.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	form.Set("t", e.srv.token)
	resp, err := e.client().PostForm(e.ts.URL+path, form)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusSeeOther {
		_, body := e.get(resp.Header.Get("Location"))
		return body
	}
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func (e *env) code(apps ...string) string {
	c, err := license.Sign(e.priv, license.License{Customer: "Ferretería El Tornillo", Machine: machine, Issued: "2026-11-19", Apps: apps})
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *env) waitJob(id string) jobView {
	e.t.Helper()
	for i := 0; i < 500; i++ {
		e.srv.mu.Lock()
		j := e.srv.jobs[id]
		e.srv.mu.Unlock()
		if j == nil || j.finished() {
			if j == nil {
				return jobView{}
			}
			return j.view()
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatal("la instalación no terminó")
	return jobView{}
}

func must(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Fatalf("falta %q en:\n%s", w, body)
		}
	}
}

func TestFullFlowFromUSB(t *testing.T) {
	e := newEnv(t, "")
	atta := catalog.App{ID: "atta-ferreteria", Name: "Atta Ferretería", Animal: "Hormiga arriera",
		Description: "Punto de venta para ferreterías.", Paid: true, Version: "0.2.0",
		Args: []string{"-datos", "{datos}", "-edicion", "ferreteria", "-licencias", "{licencias}"}}
	e.repo.Add(t, atta, "atta.exe", testkit.Zip(t, map[string]string{"atta.exe": "pos"}))
	e.repo.Add(t, catalog.App{ID: "cicada", Name: "Cicada", Description: "Música", Version: "1.0.0"}, "cicada.exe",
		testkit.Zip(t, map[string]string{"cicada.exe": "musica"}))

	_, body := e.get("/")
	must(t, body, "Preparando") // todavía no ha buscado
	e.srv.Refresh(context.Background())
	_, body = e.get("/")
	must(t, body, "Atta Ferretería", "Pago único", "Cicada", "Gratis", "Adquirir", machine,
		`id="app-atta-ferreteria"`, "Escríbenos y te lo")

	// Sin código, la de pago no se instala.
	body = e.post("/instalar/atta-ferreteria", nil)
	must(t, body, "necesita un código", "Pegar el código")

	// La gratis sí.
	e.post("/instalar/cicada", nil)
	if v := e.waitJob("cicada"); v.Err != "" {
		t.Fatal(v.Err)
	}
	e.post("/abrir/cicada", nil) // lleva primero a / (la tarea se limpia al verla)
	if len(e.launched) != 1 || filepath.Base(e.launched[0].Path) != "cicada.exe" {
		t.Fatalf("no abrió cicada: %v", e.launched)
	}

	// Código malo y luego el bueno.
	body = e.post("/codigos", url.Values{"codigo": {"ARCA1.basura.basura"}})
	must(t, body, "No se pudo activar")
	other, _ := license.Sign(e.priv, license.License{Customer: "X", Machine: "0000-0000-0000-0000", Issued: "2026-11-19", Apps: []string{"atta-ferreteria"}})
	must(t, e.post("/codigos", url.Values{"codigo": {other}}), "otro equipo")
	// Revisar un código bueno de otro computador ofrece el traslado en vez de un error seco.
	must(t, e.post("/codigos", url.Values{"codigo": {other}, "paso": {"revisar"}}), "Este código es de otro computador", "0000-0000-0000-0000", "te pasamos la licencia a este", "Es un equipo más", "300.000")
	good := e.code("atta-ferreteria")
	// Revisar muestra qué activa sin guardar nada.
	must(t, e.post("/codigos", url.Values{"codigo": {good}, "paso": {"revisar"}}), "Revisa antes de activar", "Ferretería El Tornillo", "Atta Ferretería", "Activar estos programas")
	if _, err := os.Stat(e.srv.WalletPath()); err == nil {
		t.Fatal("revisar no debe guardar el código")
	}
	must(t, e.post("/codigos", url.Values{"codigo": {"ARCA1.basura"}, "paso": {"revisar"}}), "no sirve en este equipo")
	must(t, e.post("/codigos", url.Values{"codigo": {good[:30] + "\n" + good[30:]}}), "Código activado para Ferretería El Tornillo", "Atta Ferretería")

	e.post("/instalar/atta-ferreteria", nil)
	if v := e.waitJob("atta-ferreteria"); v.Err != "" {
		t.Fatal(v.Err)
	}
	must(t, e.post("/abrir/atta-ferreteria", nil), "Abriendo Ferretería…", "¿Qué abrimos", "abierto hoy")
	cmd := e.launched[len(e.launched)-1]
	args := strings.Join(cmd.Args[1:], " ")
	must(t, args, "-edicion ferreteria", "-licencias "+e.srv.WalletPath(), filepath.Join("datos", "atta-ferreteria"))
	b, _ := os.ReadFile(e.srv.WalletPath())
	if strings.TrimSpace(string(b)) != good {
		t.Fatal("el archivo de códigos no tiene el código limpio")
	}

	// Sale una versión nueva en la USB: se ofrece actualizar.
	atta.Version = "0.3.0"
	atta.Notes = "Cartera por edades"
	e.repo.Add(t, atta, "atta.exe", testkit.Zip(t, map[string]string{"atta.exe": "pos v3"}))
	e.srv.Refresh(context.Background())
	_, body = e.get("/")
	must(t, body, "Mejora lista", "Cartera por edades", "Instalar la mejora ahora")
	e.post("/instalar/atta-ferreteria", nil)
	if v := e.waitJob("atta-ferreteria"); v.Err != "" {
		t.Fatal(v.Err)
	}
	e.get("/tarea/atta-ferreteria") // la tarea terminada redirige y avisa
	apps, _ := e.srv.Manager().List()
	if apps["atta-ferreteria"].Version != "0.3.0" {
		t.Fatal("no actualizó")
	}

	// Desinstalar.
	must(t, e.post("/desinstalar/cicada", nil), "se desinstaló", "Sus datos se conservan")
	_, body = e.get("/")
	must(t, body, `id="app-cicada"`, "Instalar")
}

func TestInternetAndUSBPickNewest(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	web := testkit.NewRepo(t, priv)
	web.Add(t, catalog.App{ID: "cicada", Name: "Cicada", Version: "2.0.0"}, "cicada.exe", testkit.Zip(t, map[string]string{"cicada.exe": "web"}))
	hs := httptest.NewServer(http.FileServer(http.Dir(web.Dir)))
	defer hs.Close()

	e := newEnv(t, hs.URL+"/"+catalog.File)
	e.srv.cfg.PublicKey = pub
	e.repo.Priv = priv
	e.repo.Add(t, catalog.App{ID: "cicada", Name: "Cicada", Version: "1.0.0"}, "cicada.exe", testkit.Zip(t, map[string]string{"cicada.exe": "usb"}))
	e.srv.Refresh(context.Background())
	_, body := e.get("/")
	must(t, body, "Cicada")
	_, body = e.get("/ajustes")
	must(t, body, "Internet", "1 programas", "Buscar de nuevo", "Carpeta de paquetes")
	e.post("/instalar/cicada", nil)
	if v := e.waitJob("cicada"); v.Err != "" || v.Source != "Internet" {
		t.Fatalf("%+v", v)
	}

	// Un catálogo de internet firmado por otro no se usa.
	e2 := newEnv(t, hs.URL+"/"+catalog.File)
	e2.srv.Refresh(context.Background())
	_, body = e2.get("/")
	must(t, body, "Todavía no hay catálogo")
	_, body = e2.get("/ajustes")
	must(t, body, "Internet", "Sin catálogo")
}

func TestSecurity(t *testing.T) {
	e := newEnv(t, "")
	// Sin token.
	resp, _ := e.client().PostForm(e.ts.URL+"/codigos", url.Values{"codigo": {"x"}})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("sin token: %d", resp.StatusCode)
	}
	// Otro sitio con el token correcto (no debería tenerlo, pero igual).
	req, _ := http.NewRequest("POST", e.ts.URL+"/codigos", strings.NewReader(url.Values{"t": {e.srv.token}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, _ = e.client().Do(req)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site: %d", resp.StatusCode)
	}
	// DNS rebinding.
	req, _ = http.NewRequest("GET", e.ts.URL+"/", nil)
	req.Host = "malo.example.com"
	resp, _ = e.client().Do(req)
	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("host: %d", resp.StatusCode)
	}
	resp, _ = e.client().Get(e.ts.URL + "/")
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("cabeceras: %v", resp.Header)
	}
	// Carpeta relativa rechazada; instalar algo que no existe.
	must(t, e.post("/carpeta", url.Values{"carpeta": {"ArcaPaquetes"}}), "ruta completa")
	must(t, e.post("/instalar/nada", nil), "no está en el catálogo")
	must(t, e.post("/abrir/nada", nil), "no está instalada")
	if _, body := e.get("/healthz"); !strings.HasPrefix(body, "arca ok") {
		t.Fatal(body)
	}
}

func TestPaidAppNeedsCodeToOpen(t *testing.T) {
	e := newEnv(t, "")
	e.repo.Add(t, catalog.App{ID: "atta-ferreteria", Name: "Atta Ferretería", Paid: true, Version: "1.0.0"}, "atta.exe",
		testkit.Zip(t, map[string]string{"atta.exe": "x"}))
	e.srv.Refresh(context.Background())
	e.post("/codigos", url.Values{"codigo": {e.code("atta-ferreteria")}})
	e.post("/instalar/atta-ferreteria", nil)
	if v := e.waitJob("atta-ferreteria"); v.Err != "" {
		t.Fatal(v.Err)
	}
	// Se borra el archivo de códigos (o el disco se pasa a otro PC): ya no abre.
	os.Remove(e.srv.WalletPath())
	if err := e.srv.Open("atta-ferreteria"); err == nil || !strings.Contains(err.Error(), "código") {
		t.Fatalf("sin código: %v", err)
	}
	if len(e.launched) != 0 {
		t.Fatal("no debía abrir")
	}
}

func TestIdleWhileInstalling(t *testing.T) {
	e := newEnv(t, "")
	e.srv.lastBeat.Store(time.Now().Add(-time.Hour).UnixNano())
	if e.srv.Idle() < time.Minute {
		t.Fatal("debía estar inactivo")
	}
	e.srv.mu.Lock()
	e.srv.jobs["x"] = &job{}
	e.srv.mu.Unlock()
	if e.srv.Idle() != 0 {
		t.Fatal("con una instalación en curso no se cierra")
	}
}

func TestSelfUpdateOffer(t *testing.T) {
	e := newEnv(t, "")
	var got string
	done := make(chan struct{})
	e.srv.cfg.Version = "0.1.0-dev"
	e.srv.cfg.OnSelfUpdate = func(p string) { got = p; close(done) }
	arca := catalog.App{ID: "arca", Name: "Arca", Version: "0.2.0", Notes: "Autoactualización"}
	e.repo.Add(t, arca, "arca.exe", testkit.Zip(t, map[string]string{"arca.exe": "nuevo"}))
	e.srv.Refresh(context.Background())
	_, body := e.get("/")
	must(t, body, "Arca 0.2.0 está disponible", "Autoactualización")
	if strings.Contains(body, `<h3>Arca</h3>`) {
		t.Fatal("Arca no debe salir como una card")
	}
	e.post("/actualizar-arca", nil)
	if v := e.waitJob("arca"); v.Err != "" {
		t.Fatal(v.Err)
	}
	_, body = e.get("/tarea/arca")
	must(t, body, "Actualizando Arca a la versión 0.2.0", `data-wait="0.1.0-dev"`)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("no llamó a OnSelfUpdate")
	}
	if b, _ := os.ReadFile(got); string(b) != "nuevo" {
		t.Fatalf("ejecutable nuevo: %q", got)
	}

	// Una versión que ya falló no se vuelve a ofrecer; una posterior sí.
	e.srv.cfg.SkipSelfVersion = "0.2.0"
	e.srv.Refresh(context.Background())
	if _, body := e.get("/"); strings.Contains(body, "está disponible") {
		t.Fatal("no debía ofrecer la versión que falló")
	}
	must(t, e.post("/actualizar-arca", nil), "No hay una versión nueva")
	// Igual o más vieja que la que corre: tampoco.
	e.srv.cfg.SkipSelfVersion, e.srv.cfg.Version = "", "0.2.0"
	if _, body := e.get("/"); strings.Contains(body, "está disponible") {
		t.Fatal("misma versión")
	}
}

func TestGreeting(t *testing.T) {
	at := func(h int) func() time.Time {
		return func() time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.Local) }
	}
	for _, c := range []struct {
		hour           int
		user, customer string
		want           string
	}{
		{8, "Miguel", "", "Buenos días, Miguel"},
		{15, "", "Ferretería El Tornillo", "Buenas tardes, Ferretería El Tornillo"},
		{22, "", "", "Buenas noches"},
		{3, "Ana", "Boutique", "Buenas noches, Ana"},
	} {
		s := &Server{cfg: Config{Now: at(c.hour), UserName: c.user}}
		if got := s.greeting(c.customer); got != c.want {
			t.Errorf("%d h: %q, quería %q", c.hour, got, c.want)
		}
	}
}

func TestTermsPage(t *testing.T) {
	e := newEnv(t, "")
	_, body := e.get("/terminos")
	must(t, body, "Términos de uso", "Ley 1581", "Un código por equipo", "no generan factura electrónica")
	_, body = e.get("/")
	must(t, body, `href="/terminos"`)
}
