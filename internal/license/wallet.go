package license

import (
	"bufio"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Wallet es el archivo de códigos del equipo: uno por línea. Las apps que abre Arca lo leen
// (Atta con -licencias) para activarse solas, así que el formato es texto plano y estable.
type Wallet struct{ Path string }

const maxWallet = 1 << 20

// Codes devuelve los códigos guardados (sin repetir), en el orden en que se agregaron.
func (w Wallet) Codes() ([]string, error) {
	f, err := os.Open(w.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > maxWallet {
		return nil, errors.New("el archivo de códigos es demasiado grande")
	}
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 64<<10)
	for sc.Scan() {
		c := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(c, Prefix+".") && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out, sc.Err()
}

// Add verifica un código para este equipo y lo guarda. Devuelve su contenido.
func (w Wallet) Add(pub ed25519.PublicKey, code, machine string, today time.Time) (*License, error) {
	code = strings.Join(strings.Fields(code), "")
	l, err := Validate(pub, code, machine, today)
	if err != nil {
		return nil, err
	}
	codes, err := w.Codes()
	if err != nil {
		return nil, err
	}
	for _, c := range codes {
		if c == code {
			return l, nil
		}
	}
	codes = append(codes, code)
	return l, writeAtomic(w.Path, []byte(strings.Join(codes, "\n")+"\n"))
}

// Entitlement es lo que un equipo puede usar según sus códigos.
type Entitlement struct {
	Apps    map[string]*License // la licencia que cubre cada app (la que vence más tarde)
	Valid   []*License
	Invalid []string // por qué no sirve cada código que no sirve
}

// Has indica si la app está cubierta.
func (e Entitlement) Has(app string) bool { return e.Apps[app] != nil }

// Entitlements evalúa todos los códigos del archivo para este equipo y fecha.
func (w Wallet) Entitlements(pub ed25519.PublicKey, machine string, today time.Time) (Entitlement, error) {
	e := Entitlement{Apps: map[string]*License{}}
	codes, err := w.Codes()
	if err != nil {
		return e, err
	}
	for _, c := range codes {
		l, err := Validate(pub, c, machine, today)
		if err != nil {
			e.Invalid = append(e.Invalid, err.Error())
			continue
		}
		e.Valid = append(e.Valid, l)
		for _, a := range l.Apps {
			if cur := e.Apps[a]; cur == nil || later(l.Expires, cur.Expires) {
				e.Apps[a] = l
			}
		}
	}
	return e, nil
}

// later compara vencimientos: vacío es "nunca vence".
func later(a, b string) bool {
	if a == "" {
		return b != ""
	}
	return b != "" && a > b
}

// writeAtomic escribe un archivo sin dejarlo a medias si se va la luz.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
