package catalog

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Source es de dónde salen el catálogo y los paquetes: internet o una carpeta (USB).
type Source interface {
	// Name describe la fuente para el usuario ("Internet", "USB E:\ArcaPaquetes").
	Name() string
	// Fetch trae el catálogo y su firma sin verificar.
	Fetch(ctx context.Context) (data, sig []byte, err error)
	// Open abre el paquete; quien llama verifica tamaño y hash.
	Open(ctx context.Context, p Package) (io.ReadCloser, error)
}

// Load trae y verifica el catálogo de una fuente.
func Load(ctx context.Context, src Source, pub ed25519.PublicKey) (*Catalog, error) {
	data, sig, err := src.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return Parse(pub, data, sig)
}

// ---------------------------------------------------------------- carpeta

// Dir es una carpeta con catalogo.json, catalogo.sig y los .zip (normalmente E:\ArcaPaquetes).
type Dir struct{ Path string }

func (d Dir) Name() string { return "Carpeta " + d.Path }

func (d Dir) Fetch(context.Context) ([]byte, []byte, error) {
	data, err := readLimited(filepath.Join(d.Path, File), MaxCatalog)
	if err != nil {
		return nil, nil, fmt.Errorf("no encuentro %s en %s: %w", File, d.Path, err)
	}
	sig, err := readLimited(filepath.Join(d.Path, SigFile), 4096)
	if err != nil {
		return nil, nil, fmt.Errorf("no encuentro la firma %s en %s", SigFile, d.Path)
	}
	return data, sig, nil
}

func (d Dir) Open(_ context.Context, p Package) (io.ReadCloser, error) {
	// p.File ya se validó como nombre simple (sin carpetas), así que no puede salirse de Path.
	return os.Open(filepath.Join(d.Path, p.File))
}

func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("archivo demasiado grande")
	}
	return b, nil
}

// FindDirs busca la carpeta ArcaPaquetes en la raíz de cada unidad dada.
func FindDirs(roots []string) []Dir {
	var out []Dir
	for _, r := range roots {
		p := filepath.Join(r, USBDir)
		if fi, err := os.Stat(filepath.Join(p, File)); err == nil && fi.Mode().IsRegular() {
			out = append(out, Dir{Path: p})
		}
	}
	return out
}

// ---------------------------------------------------------------- internet

// HTTP baja el catálogo de una dirección; los paquetes, de su url o junto al catálogo.
type HTTP struct {
	CatalogURL string
	Client     *http.Client
}

// DefaultURL es donde se publica el catálogo: el release fijo "catalogo" del repositorio de
// Arca, aparte de los releases del propio arca.exe. Los .zip van en ese mismo release (o en otra
// dirección https, indicada en la url de cada paquete).
const DefaultURL = "https://github.com/miguelacaceresrios/arca/releases/download/catalogo/" + File

// NewHTTP crea una fuente de internet con tiempos razonables para conexiones lentas.
func NewHTTP(catalogURL string) HTTP {
	return HTTP{CatalogURL: catalogURL, Client: &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ForceAttemptHTTP2:     true,
		},
		// Sin tiempo total: un paquete grande por una conexión lenta tarda; se cancela con el contexto.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("demasiadas redirecciones")
			}
			if !allowedURL(req.URL) {
				return errors.New("redirección a una dirección no segura")
			}
			return nil
		},
	}}
}

func (h HTTP) Name() string { return "Internet" }

// allowedURL exige https, salvo en el propio equipo (pruebas y desarrollo).
func allowedURL(u *url.URL) bool {
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		ip := net.ParseIP(host)
		return host == "localhost" || (ip != nil && ip.IsLoopback())
	}
	return false
}

func (h HTTP) get(ctx context.Context, raw string, limit int64) (*http.Response, error) {
	u, err := url.Parse(raw)
	if err != nil || !allowedURL(u) {
		return nil, fmt.Errorf("dirección no segura: %s", raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Arca")
	resp, err := h.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sin conexión con %s: %w", u.Host, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s respondió %s", u.Host, resp.Status)
	}
	if limit > 0 && resp.ContentLength > limit {
		resp.Body.Close()
		return nil, errors.New("respuesta demasiado grande")
	}
	return resp, nil
}

func (h HTTP) fetchSmall(ctx context.Context, raw string, limit int64) ([]byte, error) {
	resp, err := h.get(ctx, raw, limit)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("respuesta demasiado grande")
	}
	return b, nil
}

func (h HTTP) Fetch(ctx context.Context) ([]byte, []byte, error) {
	data, err := h.fetchSmall(ctx, h.CatalogURL, MaxCatalog)
	if err != nil {
		return nil, nil, err
	}
	sig, err := h.fetchSmall(ctx, h.sibling(SigFile), 4096)
	if err != nil {
		return nil, nil, err
	}
	return data, sig, nil
}

// sibling resuelve un archivo en la misma carpeta (o release) del catálogo.
func (h HTTP) sibling(name string) string {
	i := strings.LastIndex(h.CatalogURL, "/")
	return h.CatalogURL[:i+1] + url.PathEscape(name)
}

func (h HTTP) Open(ctx context.Context, p Package) (io.ReadCloser, error) {
	u := p.URL
	if u == "" {
		u = h.sibling(p.File)
	}
	resp, err := h.get(ctx, u, p.Size)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}
