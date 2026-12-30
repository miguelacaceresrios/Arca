// Package catalog define el catálogo de apps que Arca puede instalar: un JSON firmado con la
// llave del vendedor, que dice qué hay, qué versión es la última y el SHA-256 de cada paquete.
// La firma cubre los hashes, así que un paquete alterado (en internet o en una USB) se rechaza.
package catalog

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// File y SigFile son los nombres del catálogo y de su firma, en internet y en la USB.
const (
	File    = "catalogo.json"
	SigFile = "catalogo.sig"
	// USBDir es la carpeta que Arca busca en la raíz de cada unidad.
	USBDir = "ArcaPaquetes"
)

// domain separa las firmas de catálogo de las de los códigos: una nunca vale como la otra.
const domain = "arca|catalogo|v1\x00"

// MaxCatalog es el tamaño máximo aceptado del catálogo.
const MaxCatalog = 1 << 20

// MaxPackage es el tamaño máximo de un paquete.
const MaxPackage = 2 << 30

// Catalog es el contenido de catalogo.json.
type Catalog struct {
	V         int      `json:"v"`
	Published string   `json:"publicado"`
	Contact   *Contact `json:"contacto,omitempty"`
	Promo     *Promo   `json:"promo,omitempty"`  // una sola oferta (lo que leen los Arca viejos)
	Promos    []Promo  `json:"promos,omitempty"` // agenda: Arca muestra la primera que esté vigente hoy
	Apps      []App    `json:"apps"`
}

// Contact dice cómo comprar: Arca lo muestra a quien todavía no tiene código. Va dentro del
// catálogo firmado, así nadie puede cambiar el número de WhatsApp en una USB.
type Contact struct {
	Name     string `json:"nombre,omitempty"`   // quién vende ("Isometrical Digital Solutions")
	WhatsApp string `json:"whatsapp,omitempty"` // con indicativo y solo números: 573001234567
	Email    string `json:"correo,omitempty"`
	Payment  string `json:"pago,omitempty"`  // cómo se paga, en una o dos frases
	Nequi    string `json:"nequi,omitempty"` // número de Nequi para pagar (10 dígitos)
}

// Promo es el espacio de oferta del inicio de Arca. Va en el catálogo firmado: se cambia o se
// quita publicando el catálogo, sin sacar versión, y se oculta sola cuando pasa "hasta".
type Promo struct {
	Badge   string   `json:"insignia"`             // corto, en grande: "-15%"
	Title   string   `json:"titulo"`               // "Descuento de lanzamiento"
	Text    string   `json:"texto"`                // una frase con la condición
	Button  string   `json:"boton,omitempty"`      // texto del botón; por defecto "Lo quiero"
	Message string   `json:"mensaje,omitempty"`    // mensaje de WhatsApp ya escrito
	Until   string   `json:"hasta,omitempty"`      // AAAA-MM-DD, último día; vacío = sin fecha
	Percent int      `json:"porcentaje,omitempty"` // descuento sobre los programas pagos (1-90); 0 = no tacha precios
	From    string   `json:"desde,omitempty"`      // AAAA-MM-DD, primer día; vacío = desde ya
	Apps    []string `json:"programas,omitempty"`  // ids a los que aplica el descuento; vacío = todos
	Tag     string   `json:"clave,omitempty"`      // clave de campaña que va en el WhatsApp: "ENE27"
}

// For dice si el descuento aplica al programa id.
func (p *Promo) For(id string) bool {
	if p == nil || len(p.Apps) == 0 {
		return p != nil
	}
	for _, a := range p.Apps {
		if a == id {
			return true
		}
	}
	return false
}

// PromoAt es la oferta a mostrar en now: la primera vigente de la agenda o, si el catálogo no
// trae agenda, la oferta suelta. nil si no hay ninguna.
func (c *Catalog) PromoAt(now time.Time) *Promo {
	if c == nil {
		return nil
	}
	if len(c.Promos) == 0 {
		if c.Promo.Active(now) {
			return c.Promo
		}
		return nil
	}
	for i := range c.Promos {
		if c.Promos[i].Active(now) {
			return &c.Promos[i]
		}
	}
	return nil
}

// Active dice si la promo se muestra hoy (hasta el final del día "hasta").
func (p *Promo) Active(now time.Time) bool {
	if p == nil {
		return false
	}
	if p.From != "" {
		start, err := time.ParseInLocation("2006-01-02", p.From, now.Location())
		if err != nil || now.Before(start) {
			return false
		}
	}
	if p.Until == "" {
		return true
	}
	end, err := time.ParseInLocation("2006-01-02", p.Until, now.Location())
	return err == nil && now.Before(end.AddDate(0, 0, 1))
}

// Icons son los dibujos de tipo de negocio que Arca sabe mostrar.
var Icons = []string{"ferreteria", "drogueria", "boutique", "compraventa", "restaurante", "gimnasio", "citas", "agro", "app"}

// App es una app del catálogo.
type App struct {
	ID          string   `json:"id"`
	Name        string   `json:"nombre"`
	Animal      string   `json:"animal,omitempty"`
	Description string   `json:"descripcion"`
	Paid        bool     `json:"pago"`
	Version     string   `json:"version"`
	Notes       string   `json:"notas,omitempty"`
	Business    string   `json:"negocio,omitempty"` // para quién es: "Ferreterías y depósitos"
	Icon        string   `json:"icono,omitempty"`   // uno de Icons
	Features    []string `json:"incluye,omitempty"` // hasta 4 frases cortas
	Price       string   `json:"precio,omitempty"`  // "Pago único · sin mensualidad" o el valor

	// Gradual, si está, limita a qué equipos les llega sola esta versión: primero a unos pocos,
	// y si no hay quejas se sube el porcentaje. Instalarla a mano siempre se puede.
	Gradual *Gradual `json:"gradual,omitempty"`

	Args     []string           `json:"argumentos,omitempty"`
	Packages map[string]Package `json:"paquetes"`
}

// Gradual es una actualización por etapas.
type Gradual struct {
	Percent  int      `json:"porcentaje"`        // 0 a 100: parte de los equipos que la reciben sola
	Machines []string `json:"equipos,omitempty"` // equipos que la reciben siempre (clientes de confianza)
}

// AutoFor indica si esta versión se le instala sola al equipo. Cada equipo cae siempre en el
// mismo lugar de la fila para una misma app y versión, así subir de 10 % a 50 % solo agrega
// equipos, nunca cambia a quién ya le llegó.
func (a App) AutoFor(machine string) bool {
	g := a.Gradual
	if g == nil || g.Percent >= 100 {
		return true
	}
	for _, m := range g.Machines {
		if strings.EqualFold(strings.TrimSpace(m), machine) {
			return true
		}
	}
	if g.Percent <= 0 || machine == "" {
		return false
	}
	h := sha256.Sum256([]byte(strings.ToUpper(machine) + "|" + a.ID + "|" + a.Version))
	return int(binary.BigEndian.Uint16(h[:2]))%100 < g.Percent
}

// Package es el archivo .zip de una app para una plataforma.
type Package struct {
	File   string `json:"archivo"`       // nombre del .zip junto al catálogo
	URL    string `json:"url,omitempty"` // dirección https absoluta (si no está junto al catálogo)
	SHA256 string `json:"sha256"`
	Size   int64  `json:"tamano"`
	Exec   string `json:"ejecutable"` // ruta del programa dentro del .zip, con /
}

// Platform es la clave de paquete del equipo actual: "windows-amd64", "linux-amd64"...
func Platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// Package devuelve el paquete de la app para esta plataforma.
func (a App) Package() (Package, bool) {
	p, ok := a.Packages[Platform()]
	return p, ok
}

// Find busca una app por identificador.
func (c *Catalog) Find(id string) (App, bool) {
	for _, a := range c.Apps {
		if a.ID == id {
			return a, true
		}
	}
	return App{}, false
}

var (
	idRe      = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	versionRe = regexp.MustCompile(`^\d{1,6}(\.\d{1,6}){0,3}$`)
	fileRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}\.zip$`)
	hashRe    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	waRe      = regexp.MustCompile(`^[1-9][0-9]{7,14}$`)
	nequiRe   = regexp.MustCompile(`^3[0-9]{9}$`)
	tagRe     = regexp.MustCompile(`^[A-Z0-9]+$`)
	// Marcadores permitidos en los argumentos; Arca los reemplaza al abrir la app.
	placeholderRe = regexp.MustCompile(`\{[^}]*\}`)
)

// Placeholders que entiende Arca en los argumentos de una app.
const (
	PhData     = "{datos}"     // carpeta de datos propia de la app
	PhLicenses = "{licencias}" // archivo de códigos del equipo
	PhApp      = "{app}"       // carpeta donde está instalada
)

// Validate revisa que el catálogo esté bien formado. Se llama al firmar y al cargar, así un
// catálogo firmado por error con datos raros tampoco se usa.
func (c *Catalog) Validate() error {
	if c.V != 1 {
		return fmt.Errorf("versión de catálogo no soportada: %d", c.V)
	}
	if k := c.Contact; k != nil {
		if k.WhatsApp != "" && !waRe.MatchString(k.WhatsApp) {
			return fmt.Errorf("contacto: el WhatsApp va con indicativo y solo números (573001234567), no %q", k.WhatsApp)
		}
		if k.Email != "" && (len(k.Email) > 120 || !strings.Contains(k.Email, "@") || strings.ContainsAny(k.Email, " <>\"")) {
			return fmt.Errorf("contacto: correo inválido %q", k.Email)
		}
		if k.Nequi != "" && !nequiRe.MatchString(k.Nequi) {
			return fmt.Errorf("contacto: el Nequi va con los 10 números del celular, no %q", k.Nequi)
		}
		if len(k.Name) > 80 || len(k.Payment) > 400 {
			return errors.New("contacto: nombre o forma de pago demasiado largos")
		}
	}
	all := c.Promos
	if c.Promo != nil {
		all = append([]Promo{*c.Promo}, all...)
	}
	if len(c.Promos) > 24 {
		return errors.New("promos: máximo 24 ofertas en la agenda")
	}
	for i := range all {
		p := &all[i]
		if p.Badge == "" || p.Title == "" || p.Text == "" {
			return errors.New("promo: faltan insignia, titulo o texto")
		}
		if len(p.Badge) > 12 || len(p.Title) > 60 || len(p.Text) > 200 || len(p.Button) > 24 || len(p.Message) > 300 {
			return errors.New("promo: textos demasiado largos (insignia 12, titulo 60, texto 200, boton 24, mensaje 300)")
		}
		if p.Percent < 0 || p.Percent > 90 {
			return fmt.Errorf("promo: porcentaje entre 0 y 90, no %d", p.Percent)
		}
		if p.Until != "" {
			if _, err := time.Parse("2006-01-02", p.Until); err != nil {
				return fmt.Errorf("promo: \"hasta\" va como AAAA-MM-DD, no %q", p.Until)
			}
		}
		if p.From != "" {
			from, err := time.Parse("2006-01-02", p.From)
			if err != nil {
				return fmt.Errorf("promo: \"desde\" va como AAAA-MM-DD, no %q", p.From)
			}
			if p.Until != "" && p.Until < p.From {
				return fmt.Errorf("promo %q: termina (%s) antes de empezar (%s)", p.Title, p.Until, from.Format("2006-01-02"))
			}
		}
		if p.Tag != "" && (len(p.Tag) > 16 || !tagRe.MatchString(p.Tag)) {
			return fmt.Errorf("promo: clave en mayúsculas y números, no %q", p.Tag)
		}
		for _, a := range p.Apps {
			if !idRe.MatchString(a) {
				return fmt.Errorf("promo: programa inválido %q", a)
			}
		}
	}
	seen := map[string]bool{}
	for _, a := range c.Apps {
		if !idRe.MatchString(a.ID) || len(a.ID) > 40 {
			return fmt.Errorf("identificador de app inválido: %q", a.ID)
		}
		if seen[a.ID] {
			return fmt.Errorf("app repetida: %s", a.ID)
		}
		seen[a.ID] = true
		if g := a.Gradual; g != nil && (g.Percent < 0 || g.Percent > 100 || len(g.Machines) > 200) {
			return fmt.Errorf("%s: el porcentaje gradual va de 0 a 100", a.ID)
		}
		if strings.TrimSpace(a.Name) == "" || len(a.Name) > 80 || len(a.Description) > 600 || len(a.Notes) > 2000 {
			return fmt.Errorf("%s: nombre o textos inválidos", a.ID)
		}
		if len(a.Business) > 60 || len(a.Features) > 4 || len(a.Price) > 60 {
			return fmt.Errorf("%s: negocio o lista de lo que incluye demasiado largos", a.ID)
		}
		for _, f := range a.Features {
			if strings.TrimSpace(f) == "" || len(f) > 90 {
				return fmt.Errorf("%s: cada punto de «incluye» va de 1 a 90 caracteres", a.ID)
			}
		}
		if a.Icon != "" && !slices.Contains(Icons, a.Icon) {
			return fmt.Errorf("%s: ícono desconocido %q (usa: %s)", a.ID, a.Icon, strings.Join(Icons, ", "))
		}
		if !versionRe.MatchString(a.Version) {
			return fmt.Errorf("%s: versión inválida %q (usa números: 1.2.3)", a.ID, a.Version)
		}
		for _, arg := range a.Args {
			for _, ph := range placeholderRe.FindAllString(arg, -1) {
				if ph != PhData && ph != PhLicenses && ph != PhApp {
					return fmt.Errorf("%s: marcador desconocido %s en los argumentos", a.ID, ph)
				}
			}
		}
		if len(a.Packages) == 0 {
			return fmt.Errorf("%s: no tiene paquetes", a.ID)
		}
		for plat, p := range a.Packages {
			if err := p.validate(); err != nil {
				return fmt.Errorf("%s (%s): %w", a.ID, plat, err)
			}
		}
	}
	return nil
}

func (p Package) validate() error {
	if !fileRe.MatchString(p.File) {
		return fmt.Errorf("nombre de archivo inválido %q", p.File)
	}
	if p.URL != "" && !strings.HasPrefix(p.URL, "https://") {
		return errors.New("la url del paquete debe ser https")
	}
	if !hashRe.MatchString(p.SHA256) {
		return errors.New("sha256 inválido")
	}
	if p.Size <= 0 || p.Size > MaxPackage {
		return errors.New("tamaño inválido")
	}
	clean := path.Clean(p.Exec)
	if p.Exec == "" || clean != p.Exec || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") ||
		clean == ".." || strings.Contains(p.Exec, `\`) || strings.Contains(p.Exec, ":") {
		return fmt.Errorf("ruta del ejecutable inválida %q", p.Exec)
	}
	return nil
}

// Sign firma el JSON del catálogo; devuelve la firma en base64 para catalogo.sig.
func Sign(priv ed25519.PrivateKey, data []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, append([]byte(domain), data...)))
}

// Parse verifica la firma y decodifica el catálogo.
func Parse(pub ed25519.PublicKey, data, sig []byte) (*Catalog, error) {
	if len(data) > MaxCatalog {
		return nil, errors.New("el catálogo es demasiado grande")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(pub, append([]byte(domain), data...), raw) {
		return nil, errors.New("el catálogo no tiene una firma válida del vendedor")
	}
	// Campos desconocidos se ignoran: un catálogo nuevo sigue sirviendo a un Arca viejo. Los
	// cambios incompatibles suben V.
	var c Catalog
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("el catálogo está dañado: %w", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// CompareVersions devuelve -1, 0 o 1 comparando "1.2.10" con "1.2.9" número por número.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}
