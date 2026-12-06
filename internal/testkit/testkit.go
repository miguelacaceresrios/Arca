// Package testkit arma catálogos y paquetes firmados para las pruebas.
package testkit

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/miguelacaceresrios/arca/internal/catalog"
)

// Zip arma un .zip en memoria con los archivos dados (ruta → contenido).
func Zip(t testing.TB, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0o755)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Repo es una carpeta de paquetes (como la de la USB) con su catálogo firmado.
type Repo struct {
	Dir  string
	Priv ed25519.PrivateKey
	Cat  catalog.Catalog
}

// NewRepo crea una carpeta vacía.
func NewRepo(t testing.TB, priv ed25519.PrivateKey) *Repo {
	return &Repo{Dir: t.TempDir(), Priv: priv, Cat: catalog.Catalog{V: 1, Published: "2026-11-19"}}
}

// Add agrega una app con un paquete para esta plataforma y vuelve a firmar el catálogo.
func (r *Repo) Add(t testing.TB, app catalog.App, exec string, zipData []byte) {
	t.Helper()
	file := app.ID + "-" + app.Version + ".zip"
	if err := os.WriteFile(filepath.Join(r.Dir, file), zipData, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(zipData)
	app.Packages = map[string]catalog.Package{catalog.Platform(): {
		File: file, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(zipData)), Exec: exec}}
	replaced := false
	for i := range r.Cat.Apps {
		if r.Cat.Apps[i].ID == app.ID {
			r.Cat.Apps[i], replaced = app, true
		}
	}
	if !replaced {
		r.Cat.Apps = append(r.Cat.Apps, app)
	}
	r.Sign(t)
}

// Sign escribe catalogo.json y catalogo.sig.
func (r *Repo) Sign(t testing.TB) {
	t.Helper()
	data, err := json.MarshalIndent(r.Cat, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, catalog.File), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, catalog.SigFile), []byte(catalog.Sign(r.Priv, data)), 0o644); err != nil {
		t.Fatal(err)
	}
}
