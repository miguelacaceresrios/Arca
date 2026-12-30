// Package ui es la ventana de Arca: una página local (solo 127.0.0.1) que muestra el catálogo,
// las apps instaladas y los códigos del equipo.
package ui

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/install"
	"github.com/miguelacaceresrios/arca/internal/license"
	"github.com/miguelacaceresrios/arca/internal/platform"
	"github.com/miguelacaceresrios/arca/internal/selfupdate"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// assetV cambia cuando cambian los estilos o el JS: va en la dirección de esos archivos para que
// la ventana nunca use una copia vieja guardada en caché.
var assetV = func() string {
	h := sha256.New()
	for _, f := range []string{"static/arca.css", "static/arca.js"} {
		b, _ := staticFS.ReadFile(f)
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}()

// Config es lo que necesita la interfaz.
type Config struct {
	Version    string
	Root       string // carpeta de datos de Arca
	Machine    string // código del equipo
	PublicKey  ed25519.PublicKey
	DevKey     bool
	UserName   string          // nombre para el saludo; vacío: el de la cuenta de Windows
	CatalogURL string          // catálogo en internet; vacío = sin internet
	Roots      func() []string // dónde buscar ArcaPaquetes (unidades USB)
	Exe        string          // ruta de arca.exe, para los accesos directos
	ExtraRoots []string        // otras carpetas donde buscar ArcaPaquetes (la de arca.exe al abrirlo)
	Shortcuts  bool            // crear accesos directos al instalar (Windows)
	Logger     *slog.Logger
	Now        func() time.Time
	// Launch arranca una app ya armada; por defecto la deja corriendo por su cuenta.
	Launch func(*exec.Cmd) error
	// OnSelfUpdate recibe la ruta del arca.exe nuevo, ya bajado y verificado; main se encarga de
	// cambiarlo y reiniciar. Si es nil, Arca no ofrece actualizarse a sí mismo.
	OnSelfUpdate func(newExe string)
	// SkipSelfVersion es una versión de Arca que ya falló al arrancar: no se vuelve a ofrecer.
	SkipSelfVersion string
}

// Server atiende la interfaz.
type Server struct {
	cfg    Config
	mgr    *install.Manager
	wallet license.Wallet
	tpl    *template.Template
	mux    *http.ServeMux
	token  string
	log    *slog.Logger

	mu        sync.Mutex
	offers    map[string]offer
	promos    *catalog.Catalog // ofertas del inicio: las del catálogo más reciente
	contact   *catalog.Contact // cómo comprar, del catálogo más reciente que lo traiga
	sources   []sourceStatus
	extraDir  string // carpeta elegida a mano
	scanning  bool
	scannedAt time.Time
	jobs      map[string]*job
	flash     *flash

	lastBeat atomic.Int64
}

type offer struct {
	App catalog.App
	Src catalog.Source
}

type sourceStatus struct {
	Name string
	Apps int
	Err  string
}

type flash struct{ Kind, Msg string }

// New crea la interfaz.
func New(cfg Config) (*Server, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.UserName == "" {
		cfg.UserName = osUserName()
	}
	if cfg.Roots == nil {
		cfg.Roots = platform.Roots
	}
	if cfg.Launch == nil {
		cfg.Launch = func(c *exec.Cmd) error {
			if err := c.Start(); err != nil {
				return err
			}
			return c.Process.Release()
		}
	}
	tpl, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	s := &Server{
		cfg: cfg, mgr: install.New(cfg.Root), wallet: license.Wallet{Path: filepath.Join(cfg.Root, "licencias.txt")},
		tpl: tpl, mux: http.NewServeMux(), token: hex.EncodeToString(tok), log: cfg.Logger,
		offers: map[string]offer{}, jobs: map[string]*job{},
	}
	s.tpl.Funcs(template.FuncMap{
		"wa": func(number, app, machine string) string {
			return "https://wa.me/" + number + "?text=" + url.QueryEscape(s.waText(buyMsg(app, machine)))
		},
		"waMsg": func(number, msg string) string {
			return "https://wa.me/" + number + "?text=" + url.QueryEscape(s.waText(msg))
		},
		"waPaid": func(number, machine string) string {
			return "https://wa.me/" + number + "?text=" + url.QueryEscape(s.waText(paidMsg(machine)))
		},
	})
	s.mgr.Now = cfg.Now
	s.mgr.Cleanup()
	s.Beat()
	s.routes()
	return s, nil
}

// Manager da acceso al administrador de apps (lo usa main para -abrir).
func (s *Server) Manager() *install.Manager { return s.mgr }

// WalletPath es el archivo de códigos del equipo.
func (s *Server) WalletPath() string { return s.wallet.Path }

// Beat marca que la ventana sigue abierta.
func (s *Server) Beat() { s.lastBeat.Store(time.Now().UnixNano()) }

// Idle indica cuánto lleva la ventana sin dar señales; con instalaciones en curso nunca está inactivo.
func (s *Server) Idle() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if !j.finished() {
			return 0
		}
	}
	return time.Since(time.Unix(0, s.lastBeat.Load()))
}

// buyMsg es el mensaje de compra de WhatsApp; el servidor le suma los datos del negocio.
func buyMsg(app, machine string) string {
	msg := "Hola, quiero adquirir un programa de Isometrical."
	if app != "" {
		msg = "Hola, quiero adquirir " + app + "."
	}
	return msg + " El código de mi equipo es " + machine + "."
}

var funcs = template.FuncMap{
	// sigla da las dos letras del ícono de cada app, como los de Adobe: iniciales si el nombre
	// tiene dos palabras o más ("Atta Ferretería" → "AF"), o las dos primeras letras ("Cicada" → "Ci").
	"sigla": func(name string) string {
		words := strings.Fields(name)
		var out []rune
		if len(words) >= 2 {
			for _, w := range words[:2] {
				out = append(out, []rune(strings.ToUpper(w))[0])
			}
			return string(out)
		}
		r := []rune(name)
		if len(r) == 0 {
			return "?"
		}
		if len(r) == 1 {
			return strings.ToUpper(string(r))
		}
		return strings.ToUpper(string(r[0])) + strings.ToLower(string(r[1]))
	},
	"seq": func(n int) []int { return make([]int, n) },
	// extrude da los pasos (1..n) de la sombra en bloque del cartel de descuento.
	"extrude": func(n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = i + 1
		}
		return out
	},
	"lower": strings.ToLower,
	"upper": strings.ToUpper,
	"shown": displayName,
	// priceMain y priceSub parten "$1.500.000 · pago único" en el valor y la aclaración.
	"priceMain": func(p string) string { m, _, _ := strings.Cut(p, "·"); return strings.TrimSpace(m) },
	"priceSub":  func(p string) string { _, s, _ := strings.Cut(p, "·"); return strings.TrimSpace(s) },
	// discounted aplica el descuento al precio ("$1.500.000 · pago único" -> "$1.275.000").
	// Vacío si el precio no trae un número o no hay descuento.
	"needs":      func(icon string) []need { return bizNeeds[icon] },
	"discounted": discounted,
	// offFor es el descuento de la promo para un programa: 0 si la promo es de otros.
	"offFor": func(p *promoView, id string) int {
		if p == nil || !p.For(id) {
			return 0
		}
		return p.Percent
	},
	"first": func(n int, xs []string) []string {
		if len(xs) > n {
			return xs[:n]
		}
		return xs
	},
	"add1": func(n int) int { return n + 1 },
	"sub1": func(n int) int { return n - 1 },
	// shots lista las capturas de un programa que vienen dentro de Arca (static/capturas/<id>-N.jpg),
	// con el título de cada una (static/capturas/capturas.json).
	"shots": func(id string) []shot {
		var out []shot
		for i := 1; i <= 6; i++ {
			file := fmt.Sprintf("%s-%d.jpg", id, i)
			if _, err := fs.Stat(staticFS, "static/capturas/"+file); err != nil {
				break
			}
			out = append(out, shot{Src: "/static/capturas/" + file, Title: shotTitles()[file], N: i})
		}
		for i := range out {
			out[i].Total = len(out)
		}
		return out
	},
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	},
	"initial": func(s string) string {
		for _, r := range s {
			return strings.ToUpper(string(r))
		}
		return "?"
	},
	"mb": func(n int64) string {
		if n < 1<<20 {
			return fmt.Sprintf("%d KB", (n+1023)/1024)
		}
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	},
	"pct": func(done, total int64) int {
		if total <= 0 {
			return 0
		}
		return int(done * 100 / total)
	},
	// wa arma el enlace de WhatsApp con el mensaje listo: qué app quiere y el código del equipo,
	// que es lo que el vendedor necesita para emitir el código.
	"waPaid": func(number, machine string) string {
		return "https://wa.me/" + number + "?text=" + url.QueryEscape(paidMsg(machine))
	},
	// nequi muestra el número en grupos: 312 343 8422.
	"nequi": func(n string) string {
		if len(n) != 10 {
			return n
		}
		return n[:3] + " " + n[3:6] + " " + n[6:]
	},
	"wa": func(number, app, machine string) string {
		return "https://wa.me/" + number + "?text=" + url.QueryEscape(buyMsg(app, machine))
	},
	// waMsg arma un enlace de WhatsApp con un mensaje libre (servicios que no son programas).
	"waMsg": func(number, msg string) string {
		return "https://wa.me/" + number + "?text=" + url.QueryEscape(msg)
	},
	"mailto": func(addr, app, machine string) string {
		subject := "Quiero adquirir un programa de Isometrical"
		if app != "" {
			subject = "Quiero adquirir " + app
		}
		return "mailto:" + addr + "?subject=" + url.PathEscape(subject) + "&body=" + url.PathEscape("Código de mi equipo: "+machine)
	},
	"hue": func(id string) int { // color estable por app para el ícono
		h := 0
		for _, r := range id {
			h = (h*31 + int(r)) % 12
		}
		return h
	},
}

func (s *Server) routes() {
	sub, _ := fs.Sub(staticFS, "static")
	files := http.FileServer(http.FS(sub))
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		files.ServeHTTP(w, r)
	})))
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "arca ok %s", s.cfg.Version)
	})
	s.mux.HandleFunc("GET /{$}", s.home)
	s.mux.HandleFunc("GET /codigos", s.codesPage)
	s.mux.HandleFunc("GET /ajustes", s.settingsPage)
	s.mux.HandleFunc("GET /cuenta", s.accountPage)
	s.mux.HandleFunc("POST /cuenta", s.accountSave)
	s.mux.HandleFunc("POST /cuenta/foto", s.photoSave)
	s.mux.HandleFunc("GET /cuenta/foto", s.photoGet)
	s.mux.HandleFunc("GET /terminos", s.termsPage)
	s.mux.HandleFunc("POST /codigos", s.codesAdd)
	s.mux.HandleFunc("POST /buscar", s.rescan)
	s.mux.HandleFunc("POST /carpeta", s.chooseDir)
	s.mux.HandleFunc("POST /ajustes/tema", s.themeSave)
	s.mux.HandleFunc("POST /instalar/{id}", s.installStart)
	s.mux.HandleFunc("GET /tarea/{id}", s.jobPage)
	s.mux.HandleFunc("POST /tarea/{id}/cancelar", s.jobCancel)
	s.mux.HandleFunc("POST /abrir/{id}", s.openApp)
	s.mux.HandleFunc("POST /desinstalar/{id}", s.uninstall)
	s.mux.HandleFunc("POST /actualizar-arca", s.selfUpdateStart)
	s.mux.HandleFunc("POST /latido", func(w http.ResponseWriter, r *http.Request) { s.Beat(); w.WriteHeader(http.StatusNoContent) })
}

// ServeHTTP aplica las protecciones comunes: solo este equipo, sin marcos, y los POST con token.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; "+
		"form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if !strings.HasPrefix(r.URL.Path, "/static/") {
		h.Set("Cache-Control", "no-store")
	}
	if !localHost(r.Host) { // DNS rebinding: una página no puede apuntar su dominio a 127.0.0.1
		http.Error(w, "host no permitido", http.StatusMisdirectedRequest)
		return
	}
	if r.Method == http.MethodPost {
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "petición de otro sitio", http.StatusForbidden)
			return
		}
		limit := int64(64 << 10)
		if r.URL.Path == "/cuenta/foto" {
			limit = photoMaxBytes + 64<<10 // la foto de perfil
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if subtle.ConstantTimeCompare([]byte(r.FormValue("t")), []byte(s.token)) != 1 {
			http.Error(w, "la página venció; vuelve a abrir Arca", http.StatusForbidden)
			return
		}
		s.Beat()
	}
	s.mux.ServeHTTP(w, r)
}

func localHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) setFlash(kind, msg string) {
	s.mu.Lock()
	s.flash = &flash{kind, msg}
	s.mu.Unlock()
}

// Notify deja un aviso para la próxima página (lo usa main, por ejemplo tras volver de una
// actualización fallida).
func (s *Server) Notify(kind, msg string) { s.setFlash(kind, msg) }

func (s *Server) takeFlash() *flash {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.flash
	s.flash = nil
	return f
}

func (s *Server) render(w http.ResponseWriter, name string, data map[string]any) {
	data["Token"] = s.token
	data["Version"] = s.cfg.Version
	data["AssetV"] = assetV
	data["Flash"] = s.takeFlash()
	data["DevKey"] = s.cfg.DevKey
	data["Theme"] = s.theme()
	data["Photo"] = s.photoURL()
	data["Themes"] = themes
	if data["Page"] == nil {
		data["Page"] = "apps"
	}
	var buf strings.Builder
	if err := s.tpl.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Error("plantilla", "nombre", name, "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(buf.String()))
}

func back(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// ---------------------------------------------------------------- catálogo

// Refresh busca el catálogo en internet y en las USB, y se queda con la versión más nueva de
// cada app (si empatan, la de la USB: copia más rápido).
func (s *Server) Refresh(ctx context.Context) {
	s.mu.Lock()
	if s.scanning {
		s.mu.Unlock()
		return
	}
	s.scanning = true
	extra := s.extraDir
	s.mu.Unlock()

	var srcs []catalog.Source
	if s.cfg.CatalogURL != "" {
		srcs = append(srcs, catalog.NewHTTP(s.cfg.CatalogURL))
	}
	seen := map[string]bool{}
	roots := append(s.cfg.Roots(), s.cfg.ExtraRoots...)
	for _, d := range catalog.FindDirs(roots) {
		seen[d.Path] = true
		srcs = append(srcs, d)
	}
	if extra != "" && !seen[extra] {
		srcs = append(srcs, catalog.Dir{Path: extra})
	}

	type result struct {
		src catalog.Source
		cat *catalog.Catalog
		err error
	}
	results := make([]result, len(srcs))
	var wg sync.WaitGroup
	for i, src := range srcs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			c, err := catalog.Load(cctx, src, s.cfg.PublicKey)
			results[i] = result{src, c, err}
		}()
	}
	wg.Wait()

	offers := map[string]offer{}
	var contact *catalog.Contact
	var contactFrom string
	var promo *catalog.Catalog
	promoFrom, anyOK := "", false
	var status []sourceStatus
	for _, r := range results {
		st := sourceStatus{Name: r.src.Name()}
		if r.err != nil {
			st.Err = r.err.Error()
			s.log.Warn("fuente sin catálogo", "fuente", st.Name, "error", r.err)
		} else {
			if r.cat.Contact != nil && (contact == nil || r.cat.Published > contactFrom) {
				contact, contactFrom = r.cat.Contact, r.cat.Published
			}
			// La promo la decide el catálogo más reciente: si ese ya no la trae, se quita.
			if !anyOK || r.cat.Published > promoFrom {
				promo, promoFrom, anyOK = r.cat, r.cat.Published, true
			}
			for _, a := range r.cat.Apps {
				if _, ok := a.Package(); !ok {
					continue
				}
				st.Apps++
				cur, ok := offers[a.ID]
				cmp := 0
				if ok {
					cmp = catalog.CompareVersions(a.Version, cur.App.Version)
				}
				_, local := r.src.(catalog.Dir)
				if !ok || cmp > 0 || (cmp == 0 && local) {
					offers[a.ID] = offer{a, r.src}
				}
			}
		}
		status = append(status, st)
	}
	s.mu.Lock()
	s.offers, s.sources, s.scanning, s.scannedAt = offers, status, false, s.cfg.Now()
	if contact != nil {
		s.contact = contact
	}
	if anyOK {
		s.promos = promo
	}
	s.mu.Unlock()
}

// card es una app tal como se muestra.
type card struct {
	ID, Name, Animal, Description, Notes string
	Paid, Entitled, Installed, Available bool
	InstalledVersion, OfferVersion       string
	Update                               bool
	Size                                 int64
	Source                               string
	Job                                  *jobView
	ExpiresOn                            string
	Business, Icon, Price                string
	Features                             []string
	LastOpened                           string
}

// adviceApps son los programas de pago que ofrece «¿Cuál me conviene?»: los del catálogo, tenga
// o no el cliente su licencia (si ya lo tiene, la recomendación lo dice y ofrece abrirlo).
func adviceApps(mine, other []card) []card {
	var out []card
	for _, c := range append(append([]card{}, mine...), other...) {
		if c.Paid && c.Available {
			out = append(out, c)
		}
	}
	sortCards(out)
	return out
}

// businessWords reconoce el tipo de negocio por su nombre («Ferretería La Luz» → ferretería).
var businessWords = map[string][]string{
	"ferreteria":  {"ferret", "depósito", "deposito", "materiales", "construc", "eléctric", "electric", "pintur"},
	"drogueria":   {"drog", "farma", "botica"},
	"boutique":    {"boutique", "ropa", "moda", "calzado", "almacén", "almacen", "tienda de ropa"},
	"compraventa": {"compraventa", "compra venta", "prender", "empeño", "joyer"},
}

// suggestApp elige la recomendación con la que abre el asistente, para no preguntarle al cliente
// lo que ya sabemos: primero un programa que ya tenga instalado; si no, el que encaje con el nombre
// de su negocio en «Mi cuenta». Vacío = el asistente empieza por la primera pregunta.
func suggestApp(apps []card, business string) string {
	for _, c := range apps {
		if c.Installed && c.Entitled {
			return "rec-" + c.ID
		}
	}
	b := strings.ToLower(business)
	if b == "" {
		return ""
	}
	for _, c := range apps {
		for _, w := range businessWords[c.Icon] {
			if strings.Contains(b, w) {
				return "rec-" + c.ID
			}
		}
	}
	return ""
}

// displayName es como lo ve el cliente: solo el negocio («Camponotus Ferretería» → «Ferretería»).
// El nombre del programa (Camponotus) queda para la info interna y para hablar con soporte.
func displayName(name string) string {
	if _, e, ok := strings.Cut(name, " "); ok && strings.TrimSpace(e) != "" {
		return strings.TrimSpace(e)
	}
	return name
}

// iconFor elige el dibujo de la app: el que diga el catálogo o, si no dice, el del final de su
// identificador (atta-ferreteria → ferreteria).
func iconFor(a catalog.App) string {
	if a.Icon != "" {
		return a.Icon
	}
	for _, ic := range catalog.Icons {
		if strings.HasSuffix(a.ID, "-"+ic) || a.ID == ic {
			return ic
		}
	}
	return "app"
}

func (s *Server) cards() ([]card, []card, error) {
	installed, err := s.mgr.List()
	if err != nil {
		return nil, nil, err
	}
	ent, _ := s.wallet.Entitlements(s.cfg.PublicKey, s.cfg.Machine, s.cfg.Now())
	s.mu.Lock()
	defer s.mu.Unlock()
	byID := map[string]*card{}
	for id, a := range installed {
		if id == selfupdate.ID {
			continue // Arca no se muestra como una app más
		}
		byID[id] = &card{ID: id, Name: a.Name, Paid: a.Paid, Installed: true, InstalledVersion: a.Version}
	}
	for id, o := range s.offers {
		if id == selfupdate.ID {
			continue
		}
		c := byID[id]
		if c == nil {
			c = &card{ID: id}
			byID[id] = c
		}
		p, _ := o.App.Package()
		c.Name, c.Animal, c.Description, c.Notes, c.Paid = o.App.Name, o.App.Animal, o.App.Description, o.App.Notes, o.App.Paid
		c.Available, c.OfferVersion, c.Size, c.Source = true, o.App.Version, p.Size, o.Src.Name()
		c.Update = c.Installed && catalog.CompareVersions(o.App.Version, c.InstalledVersion) > 0
		c.Business, c.Icon, c.Features, c.Price = o.App.Business, iconFor(o.App), o.App.Features, o.App.Price
	}
	opened := s.openedAt()
	var mine, other []card
	for id, c := range byID {
		if t, ok := opened[id]; ok {
			c.LastOpened = humanWhen(t, s.cfg.Now())
		}
		if l := ent.Apps[id]; l != nil {
			c.Entitled, c.ExpiresOn = true, l.Expires
		}
		if j := s.jobs[id]; j != nil {
			v := j.view()
			c.Job = &v
		}
		if c.Installed {
			mine = append(mine, *c)
		} else {
			other = append(other, *c)
		}
	}
	sortCards(mine)
	sortCards(other)
	return mine, other, nil
}

func sortCards(cs []card) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Entitled != cs[j].Entitled { // primero lo que el cliente ya pagó
			return cs[i].Entitled
		}
		return strings.ToLower(cs[i].Name) < strings.ToLower(cs[j].Name)
	})
}

// shot es una captura de un programa para la galería «Así se ve».
type shot struct {
	Src, Title string
	N, Total   int
}

var (
	titlesOnce sync.Once
	titles     map[string]string
)

func shotTitles() map[string]string {
	titlesOnce.Do(func() {
		titles = map[string]string{}
		if b, err := fs.ReadFile(staticFS, "static/capturas/capturas.json"); err == nil {
			_ = json.Unmarshal(b, &titles)
		}
	})
	return titles
}

// openedPath guarda cuándo se abrió cada programa por última vez, para mostrarlo en su tarjeta.
func (s *Server) openedPath() string { return filepath.Join(s.cfg.Root, "abiertos.json") }

func (s *Server) openedAt() map[string]time.Time {
	m := map[string]time.Time{}
	if b, err := os.ReadFile(s.openedPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (s *Server) markOpened(id string) {
	m := s.openedAt()
	m[id] = s.cfg.Now()
	if b, err := json.Marshal(m); err == nil {
		tmp := s.openedPath() + ".tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			_ = os.Rename(tmp, s.openedPath())
		}
	}
}

// humanWhen dice "hoy 9:15 a. m.", "ayer" o la fecha.
func humanWhen(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	day := time.Date(y1, m1, d1, 12, 0, 0, 0, time.Local)
	today := time.Date(y2, m2, d2, 12, 0, 0, 0, time.Local)
	switch today.Sub(day).Round(24*time.Hour) / (24 * time.Hour) {
	case 0:
		h, ampm := t.Hour(), "a. m."
		if h >= 12 {
			ampm = "p. m."
		}
		if h = h % 12; h == 0 {
			h = 12
		}
		return fmt.Sprintf("hoy %d:%02d %s", h, t.Minute(), ampm)
	case 1:
		return "ayer"
	}
	meses := []string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}
	return fmt.Sprintf("%d %s", d1, meses[m1-1])
}

// osUserName devuelve el primer nombre de la cuenta del equipo ("Miguel Ángel Cáceres" → "Miguel").
// Si la cuenta no tiene nombre para mostrar, usa el nombre de usuario sin el dominio.
func osUserName() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(u.Name)
	if name == "" {
		name = u.Username
		if i := strings.LastIndexAny(name, `\/`); i >= 0 {
			name = name[i+1:]
		}
	}
	if f := strings.Fields(name); len(f) > 0 {
		name = f[0]
	}
	r := []rune(name)
	if len(r) == 0 || len(r) > 30 {
		return ""
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// greeting saluda según la hora del equipo y, si lo sabe, por el nombre.
func (s *Server) greeting(customer string) string {
	h := s.cfg.Now().Hour()
	g := "Buenas noches"
	switch {
	case h >= 5 && h < 12:
		g = "Buenos días"
	case h >= 12 && h < 19:
		g = "Buenas tardes"
	}
	name := s.cfg.UserName
	if name == "" {
		name = customer
	}
	if name == "" {
		return g
	}
	return g + ", " + name
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	mine, other, err := s.cards()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	promo := s.activePromo()
	data := map[string]any{"Mine": mine, "Other": other, "Sources": s.sources, "Scanning": s.scanning,
		"Scanned": !s.scannedAt.IsZero(), "ExtraDir": s.extraDir, "Machine": s.cfg.Machine, "Contact": s.contact,
		"Webs": webPlans, "Promo": promo, "Custom": customPlans, "Extras": softwareExtras, "Compare": compareRows}
	customer := ""
	if ent, err := s.wallet.Entitlements(s.cfg.PublicKey, s.cfg.Machine, s.cfg.Now()); err == nil && len(ent.Valid) > 0 {
		customer = ent.Valid[0].Customer
	}
	data["Greeting"] = s.greeting(customer)
	advice := adviceApps(mine, other)
	data["Advice"] = advice
	acc, _ := s.account()
	data["Suggest"] = suggestApp(advice, acc.Business)
	busy := s.scanning || s.scannedAt.IsZero()
	for _, j := range s.jobs {
		busy = busy || !j.finished()
	}
	s.mu.Unlock()
	if busy {
		data["Refresh"] = 2
	}
	if o, ok := s.selfOffer(); ok {
		p, _ := o.App.Package()
		data["SelfUpdate"] = map[string]any{"Version": o.App.Version, "Notes": o.App.Notes, "Size": p.Size, "Source": o.Src.Name()}
	}
	s.render(w, "home", data)
}

func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	go s.Refresh(context.Background())
	time.Sleep(150 * time.Millisecond) // que alcance a marcar "buscando"
	back(w, r, returnTo(r))
}

// returnTo es a dónde volver después de un formulario que existe en varias páginas.
func returnTo(r *http.Request) string {
	if r.FormValue("volver") == "/ajustes" {
		return "/ajustes"
	}
	return "/"
}

// termsPage son las condiciones de uso y el tratamiento de datos, dentro de Arca para leerlas sin internet.
func (s *Server) termsPage(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	data := map[string]any{"Page": "terminos", "Contact": s.contact}
	s.mu.Unlock()
	s.render(w, "terms", data)
}

// settingsPage reúne lo que no es comprar ni abrir: de dónde salen los programas, el código del
// equipo, la carpeta de datos y la versión de Arca.
func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	installed, _ := s.mgr.List()
	n := 0
	for id := range installed {
		if id != selfupdate.ID {
			n++
		}
	}
	s.mu.Lock()
	data := map[string]any{"Page": "ajustes", "Sources": s.sources, "Scanning": s.scanning, "Scanned": !s.scannedAt.IsZero(),
		"ExtraDir": s.extraDir, "Machine": s.cfg.Machine, "Contact": s.contact, "Root": s.cfg.Root, "Installed": n}
	busy := s.scanning || s.scannedAt.IsZero()
	s.mu.Unlock()
	if busy {
		data["Refresh"] = 2
	}
	if o, ok := s.selfOffer(); ok {
		p, _ := o.App.Package()
		data["SelfUpdate"] = map[string]any{"Version": o.App.Version, "Notes": o.App.Notes, "Size": p.Size, "Source": o.Src.Name()}
	}
	s.render(w, "settings", data)
}

func (s *Server) chooseDir(w http.ResponseWriter, r *http.Request) {
	dir := strings.Trim(strings.TrimSpace(r.FormValue("carpeta")), `"`)
	if dir != "" && !filepath.IsAbs(dir) {
		s.setFlash("error", "Escribe la ruta completa de la carpeta, por ejemplo E:\\ArcaPaquetes.")
		back(w, r, returnTo(r))
		return
	}
	s.mu.Lock()
	s.extraDir = filepath.Clean(dir)
	if dir == "" {
		s.extraDir = ""
	}
	s.mu.Unlock()
	s.rescan(w, r)
}

// ---------------------------------------------------------------- códigos

func (s *Server) codesPage(w http.ResponseWriter, r *http.Request) {
	ent, err := s.wallet.Entitlements(s.cfg.PublicKey, s.cfg.Machine, s.cfg.Now())
	data := map[string]any{"Machine": s.cfg.Machine, "Valid": ent.Valid, "Invalid": ent.Invalid, "Code": "", "Names": s.names(), "Page": "codigos"}
	if err != nil {
		data["Error"] = err.Error()
	}
	s.render(w, "codes", data)
}

func (s *Server) codesAdd(w http.ResponseWriter, r *http.Request) {
	code := r.FormValue("codigo")
	if r.FormValue("paso") == "revisar" {
		// Primero se muestra qué activa el código; se guarda solo cuando la persona confirma.
		ent, _ := s.wallet.Entitlements(s.cfg.PublicKey, s.cfg.Machine, s.cfg.Now())
		data := map[string]any{"Machine": s.cfg.Machine, "Valid": ent.Valid, "Invalid": ent.Invalid, "Code": code,
			"Names": s.names(), "Page": "codigos"}
		if l, err := license.Validate(s.cfg.PublicKey, code, s.cfg.Machine, s.cfg.Now()); err != nil {
			if old, perr := license.Parse(s.cfg.PublicKey, code); perr == nil && old.Machine != s.cfg.Machine {
				data["Move"] = s.moveData(old) // código bueno, de otro computador: se ofrece el traslado
			} else {
				data["Error"] = "Ese código no sirve en este equipo: " + err.Error()
			}
		} else {
			data["Preview"] = l
		}
		s.render(w, "codes", data)
		return
	}

	l, err := s.wallet.Add(s.cfg.PublicKey, code, s.cfg.Machine, s.cfg.Now())
	if err != nil {
		ent, _ := s.wallet.Entitlements(s.cfg.PublicKey, s.cfg.Machine, s.cfg.Now())
		s.render(w, "codes", map[string]any{"Machine": s.cfg.Machine, "Valid": ent.Valid, "Invalid": ent.Invalid,
			"Code": code, "Error": "No se pudo activar: " + err.Error(), "Names": s.names(), "Page": "codigos"})
		return
	}
	s.log.Info("código activado", "id", l.ID, "cliente", l.Customer, "apps", strings.Join(l.Apps, ","))
	s.setFlash("ok", "Código activado para "+l.Customer+". Ya puedes instalar: "+s.appNames(l.Apps)+".")
	back(w, r, "/")
}

// moveData arma el aviso de traslado: el código es legítimo pero de otro computador (el cliente
// cambió de equipo). Lleva el mensaje de WhatsApp con todo lo que hace falta para emitir el nuevo.
func (s *Server) moveData(l *license.License) map[string]any {
	d := map[string]any{"Customer": l.Customer, "Apps": s.appNames(l.Apps), "Old": l.Machine, "ExtraPrice": extraPrice()}
	s.mu.Lock()
	contact := s.contact
	s.mu.Unlock()
	if contact != nil && contact.WhatsApp != "" {
		msg := "Hola, cambié de computador. Quiero pasar mi licencia " + l.ID + " (" + l.Customer + ": " + s.appNames(l.Apps) +
			") del equipo " + l.Machine + " a este equipo nuevo: " + s.cfg.Machine + "."
		d["Wa"] = "https://wa.me/" + contact.WhatsApp + "?text=" + url.QueryEscape(s.waText(msg))
		extra := "Hola, quiero usar " + s.appNames(l.Apps) + " también en este equipo (equipo adicional). Mi licencia es " + l.ID +
			" (" + l.Customer + ") del equipo " + l.Machine + "; el código de este equipo es " + s.cfg.Machine + "."
		d["WaExtra"] = "https://wa.me/" + contact.WhatsApp + "?text=" + url.QueryEscape(s.waText(extra))
	}
	return d
}

// names traduce identificadores de app a sus nombres (del catálogo o de lo instalado).
func (s *Server) names() map[string]string {
	m := map[string]string{}
	if apps, err := s.mgr.List(); err == nil {
		for id, a := range apps {
			m[id] = a.Name
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, o := range s.offers {
		m[id] = o.App.Name
	}
	return m
}

func (s *Server) appNames(ids []string) string {
	m := s.names()
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id
		if n := m[id]; n != "" {
			out[i] = n
		}
	}
	return strings.Join(out, ", ")
}

// ---------------------------------------------------------------- instalar, abrir, quitar

func (s *Server) entitled(id string) bool {
	ent, _ := s.wallet.Entitlements(s.cfg.PublicKey, s.cfg.Machine, s.cfg.Now())
	return ent.Has(id)
}

func (s *Server) installStart(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	o, ok := s.offers[id]
	running := s.jobs[id] != nil && !s.jobs[id].finished()
	s.mu.Unlock()
	switch {
	case !ok:
		s.setFlash("error", "Esa app no está en el catálogo. Conéctate a internet o pon la USB de paquetes y busca de nuevo.")
	case running:
		back(w, r, "/tarea/"+id)
		return
	case o.App.Paid && !s.entitled(id):
		s.setFlash("error", displayName(o.App.Name)+" necesita un código que la incluya. Pídelo con el código de este equipo: "+s.cfg.Machine+".")
		back(w, r, "/codigos")
		return
	default:
		s.startJob(o)
		back(w, r, "/tarea/"+id)
		return
	}
	back(w, r, "/")
}

func (s *Server) openApp(w http.ResponseWriter, r *http.Request) {
	if err := s.Open(r.PathValue("id")); err != nil {
		s.setFlash("error", err.Error())
	}
	back(w, r, "/")
}

// ErrNotEntitled indica que falta un código para esa app.
var ErrNotEntitled = errors.New("falta el código")

// Open abre una app instalada, revisando antes que el equipo tenga código si es de pago.
func (s *Server) Open(id string) error {
	apps, err := s.mgr.List()
	if err != nil {
		return err
	}
	a, ok := apps[id]
	if !ok {
		return errors.New("esa app no está instalada")
	}
	if a.Paid && !s.entitled(id) {
		return fmt.Errorf("%w: %s necesita un código vigente para este equipo (%s)", ErrNotEntitled, a.Name, s.cfg.Machine)
	}
	cmd, err := s.mgr.Command(id, s.wallet.Path)
	if err != nil {
		return err
	}
	acc, _ := s.account()
	cmd.Env = append(os.Environ(), acc.Env()...)
	if err := s.cfg.Launch(cmd); err != nil {
		return fmt.Errorf("no se pudo abrir %s: %w", a.Name, err)
	}
	s.log.Info("app abierta", "app", id, "version", a.Version)
	s.markOpened(id)
	s.setFlash("ok", "Abriendo "+displayName(a.Name)+"…")
	return nil
}

func (s *Server) uninstall(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	apps, _ := s.mgr.List()
	name := apps[id].Name
	if err := s.mgr.Uninstall(id); err != nil {
		s.setFlash("error", err.Error())
	} else {
		if s.cfg.Shortcuts {
			platform.RemoveShortcut(name)
			if acc, saved := s.account(); saved {
				platform.RemoveShortcut(acc.Business) // apuntaba quizá a la app que se fue
				s.businessShortcut(acc)
			}
		}
		s.log.Info("app desinstalada", "app", id)
		s.setFlash("ok", name+" se desinstaló. Sus datos se conservan: si la vuelves a instalar, sigue donde ibas.")
	}
	back(w, r, "/")
}

// ---------------------------------------------------------------- actualizar Arca

// numericVersion quita el sufijo de desarrollo ("0.1.0-dev" → "0.1.0") para comparar.
func numericVersion(v string) string {
	v, _, _ = strings.Cut(v, "-")
	return v
}

// selfOffer devuelve la versión de Arca del catálogo si es más nueva que la que corre.
func (s *Server) selfOffer() (offer, bool) {
	if s.cfg.OnSelfUpdate == nil {
		return offer{}, false
	}
	s.mu.Lock()
	o, ok := s.offers[selfupdate.ID]
	s.mu.Unlock()
	if !ok || o.App.Version == s.cfg.SkipSelfVersion || catalog.CompareVersions(o.App.Version, numericVersion(s.cfg.Version)) <= 0 {
		return offer{}, false
	}
	return o, true
}

func (s *Server) selfUpdateStart(w http.ResponseWriter, r *http.Request) {
	o, ok := s.selfOffer()
	if !ok {
		s.setFlash("error", "No hay una versión nueva de Arca en el catálogo.")
		back(w, r, "/")
		return
	}
	s.mu.Lock()
	running := s.jobs[selfupdate.ID] != nil && !s.jobs[selfupdate.ID].finished()
	s.mu.Unlock()
	if !running {
		s.startJob(o)
	}
	back(w, r, "/tarea/"+selfupdate.ID)
}

// finishSelfUpdate muestra la página de espera y le pasa el ejecutable nuevo a main. Se le da
// un momento a la respuesta para que llegue a la ventana antes de que el servidor se cierre.
func (s *Server) finishSelfUpdate(w http.ResponseWriter) {
	apps, err := s.mgr.List()
	a, ok := apps[selfupdate.ID]
	if err != nil || !ok {
		http.Error(w, "no se encontró la versión nueva de Arca", http.StatusInternalServerError)
		return
	}
	newExe := filepath.Join(s.mgr.VersionDir(a.ID, a.Version), filepath.FromSlash(a.Exec))
	s.render(w, "updating", map[string]any{"From": s.cfg.Version, "To": a.Version})
	go func() {
		time.Sleep(400 * time.Millisecond)
		s.cfg.OnSelfUpdate(newExe)
	}()
}

// promoView es la promo lista para pintar: con los días que faltan y la fecha en palabras.
type promoView struct {
	catalog.Promo
	DaysLeft  int    // días que quedan contando hoy; 0 si no tiene fecha
	UntilText string // "31 de enero"
}

var meses = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}

// activePromo es la promo a mostrar hoy, o nil. Llamar con s.mu tomado.
func (s *Server) activePromo() *promoView {
	now := s.cfg.Now()
	p := s.promos.PromoAt(now)
	if p == nil {
		return nil
	}
	v := &promoView{Promo: *p}
	if v.Button == "" {
		v.Button = "Lo quiero"
	}
	if v.Message == "" {
		v.Message = "Hola, vi la promoción \"" + v.Title + "\" en Arca y la quiero."
	}
	if v.Tag != "" {
		v.Message += " (" + v.Tag + ")"
	}
	if end, err := time.ParseInLocation("2006-01-02", v.Until, now.Location()); err == nil {
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		v.DaysLeft = int(end.Sub(today).Hours()/24+0.5) + 1
		v.UntilText = fmt.Sprintf("%d de %s", end.Day(), meses[end.Month()-1])
	}
	return v
}

// discounted calcula el precio con descuento, redondeado a mil, con puntos de miles.
func discounted(price string, pct int) string {
	main, _, _ := strings.Cut(price, "·")
	var n int64
	digits := 0
	for _, r := range main {
		if r >= '0' && r <= '9' {
			n = n*10 + int64(r-'0')
			digits++
		}
	}
	if pct <= 0 || pct >= 100 || digits == 0 || digits > 15 {
		return ""
	}
	v := (n*int64(100-pct)/100 + 500) / 1000 * 1000
	s := strconv.FormatInt(v, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return "$" + b.String()
}

// extraPrice es el precio de un equipo adicional, el mismo de la tabla de servicios.
func extraPrice() string {
	for _, e := range softwareExtras {
		if e.K == "Equipo adicional" {
			return strings.TrimPrefix(e.V, "+")
		}
	}
	return ""
}

// paidMsg avisa que ya se pagó por Nequi; la persona adjunta el comprobante en WhatsApp.
func paidMsg(machine string) string {
	return "Hola, ya pagué por Nequi. Te envío el comprobante. El código de mi equipo es " + machine + "."
}

// need es un momento del día del negocio y cómo lo resuelve el programa: así cada tarjeta habla
// del negocio de quien la lee, no de funciones sueltas.
type need struct{ When, What string }

var bizNeeds = map[string][]need{
	"ferreteria": {
		{"Te piden 3 metros de manguera", "Vendes por metro, kilo o bulto y el inventario se descuenta solo."},
		{"Un maestro lleva y paga el viernes", "Queda en su fiado, con cupo, y le cobras con un toque."},
		{"Se está acabando el cemento", "El pedido sugerido te dice cuánto pedir y a qué proveedor."},
	},
	"drogueria": {
		{"Llega el pedido del laboratorio", "Guardas cada lote con su fecha de vencimiento."},
		{"Vendes acetaminofén", "Sale primero el lote que vence antes, sin pensarlo."},
		{"Algo vence el otro mes", "Te avisa con tiempo para venderlo o devolverlo."},
	},
	"boutique": {
		{"¿La tienes en M y en negro?", "Lo ves en la cuadrícula talla × color al instante."},
		{"Una clienta aparta con abono", "Queda con fecha límite y el saldo a la vista. Adiós cuaderno."},
		{"Cierras el mes", "Sabes qué talla y color se vende y cuál se queda colgado."},
	},
	"compraventa": {
		{"Traen una cadena de oro", "Haces el contrato con el kilataje y los intereses calculados."},
		{"El cliente renueva o abona", "Queda en el contrato con su nueva fecha, sin cuentas a mano."},
		{"Fin de mes", "El libro para la UIAF ya está listo para entregar."},
	},
}
