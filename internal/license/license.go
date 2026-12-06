// Package license implementa los códigos de Arca: una clave firmada con Ed25519 que dice qué
// apps puede usar un equipo. Se verifica sin internet.
//
// El formato es el mismo que acepta Atta (el punto de venta) desde su versión con soporte para
// Arca: misma llave, mismo contenido JSON, mismo código de equipo. Si se cambia algo aquí hay que
// cambiarlo igual en Atta (internal/license), o los códigos dejan de servir en uno de los dos.
package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Prefix identifica un código de Arca.
const Prefix = "ARCA1"

// PublicKeyB64 es la llave pública que verifica códigos y catálogos. La de este archivo es la de
// DESARROLLO (su privada está en dev/licencia-dev.key); para vender se compila con la propia:
//
//	go build -ldflags "-X github.com/miguelacaceresrios/arca/internal/license.PublicKeyB64=<llave>"
//
// Debe ser la misma con la que se compila Atta, para que un solo código sirva en los dos.
var PublicKeyB64 = DevPublicKeyB64

// DevPublicKeyB64 es la llave pública de desarrollo (la misma de Atta).
const DevPublicKeyB64 = "x3MZTVxdPRJDPjOhHGJX4G+olan4JuX2pAkli8UTY+A="

// License es el contenido firmado de un código. Los nombres JSON son los de Atta.
type License struct {
	V        int      `json:"v"`
	ID       string   `json:"id"`
	Customer string   `json:"cliente"`
	NIT      string   `json:"nit,omitempty"`
	Edition  string   `json:"edicion"` // en los códigos de Arca siempre "-"
	Machine  string   `json:"equipo"`
	Issued   string   `json:"emitida"`
	Expires  string   `json:"vence,omitempty"`
	Apps     []string `json:"apps"`
}

// appIDRe es la forma de un identificador de app: minúsculas, números y guiones.
var appIDRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidAppID indica si un identificador de app tiene la forma correcta.
func ValidAppID(id string) bool { return len(id) <= 40 && appIDRe.MatchString(id) }

// PublicKey decodifica la llave pública compilada en el programa.
func PublicKey() (ed25519.PublicKey, error) { return DecodePublicKey(PublicKeyB64) }

// DecodePublicKey decodifica una llave pública en base64.
func DecodePublicKey(b64 string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("llave pública inválida")
	}
	return ed25519.PublicKey(raw), nil
}

// IsDevKey indica si el programa está compilado con la llave de desarrollo.
func IsDevKey() bool { return strings.TrimSpace(PublicKeyB64) == DevPublicKeyB64 }

// NewID genera un identificador corto para un código.
func NewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

// Sign firma un código y devuelve el texto que se le entrega al cliente.
func Sign(priv ed25519.PrivateKey, l License) (string, error) {
	l.V, l.Edition = 1, "-"
	if l.ID == "" {
		l.ID = NewID()
	}
	m, err := NormalizeMachine(l.Machine)
	if err != nil {
		return "", err
	}
	l.Machine = m
	if strings.TrimSpace(l.Customer) == "" || l.Issued == "" || len(l.Apps) == 0 {
		return "", errors.New("faltan datos: cliente, fecha y al menos una app son obligatorios")
	}
	for _, a := range l.Apps {
		if !ValidAppID(a) {
			return "", fmt.Errorf("identificador de app inválido: %q", a)
		}
	}
	if l.Expires != "" {
		if _, err := time.Parse("2006-01-02", l.Expires); err != nil {
			return "", errors.New("la fecha de vencimiento debe tener formato AAAA-MM-DD")
		}
	}
	payload, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	return Prefix + "." + enc.EncodeToString(payload) + "." + enc.EncodeToString(ed25519.Sign(priv, payload)), nil
}

// Parse verifica la firma de un código y devuelve su contenido.
func Parse(pub ed25519.PublicKey, code string) (*License, error) {
	code = strings.Join(strings.Fields(code), "") // WhatsApp y el correo parten las líneas largas
	parts := strings.Split(code, ".")
	if len(parts) != 3 || parts[0] != Prefix {
		return nil, errors.New("el código no tiene el formato correcto (empieza por " + Prefix + ".)")
	}
	enc := base64.RawURLEncoding
	payload, err1 := enc.DecodeString(parts[1])
	sig, err2 := enc.DecodeString(parts[2])
	if err1 != nil || err2 != nil {
		return nil, errors.New("el código está incompleto o dañado")
	}
	if !ed25519.Verify(pub, payload, sig) {
		return nil, errors.New("el código no es válido (firma incorrecta)")
	}
	var l License
	if err := json.Unmarshal(payload, &l); err != nil || len(l.Apps) == 0 {
		return nil, errors.New("el código está dañado")
	}
	return &l, nil
}

// Validate verifica que un código sirva para este equipo en esta fecha.
func Validate(pub ed25519.PublicKey, code, machine string, today time.Time) (*License, error) {
	l, err := Parse(pub, code)
	if err != nil {
		return nil, err
	}
	if l.Machine != machine {
		return nil, fmt.Errorf("el código es para otro equipo (%s); este equipo es %s", l.Machine, machine)
	}
	if l.Expires != "" {
		exp, err := time.ParseInLocation("2006-01-02", l.Expires, time.Local)
		if err != nil {
			return nil, errors.New("la fecha de vencimiento del código es inválida")
		}
		if today.After(exp) {
			return nil, fmt.Errorf("el código venció el %s", l.Expires)
		}
	}
	return l, nil
}

// Covers indica si el código incluye la app.
func (l *License) Covers(app string) bool { return slices.Contains(l.Apps, app) }

// MachineCode convierte el identificador crudo del equipo en el código corto que el cliente
// le dicta al vendedor: "1A2B-3C4D-5E6F-7A8B".
//
// El prefijo "atta|" viene de Atta y queda fijo: así los dos programas dan el mismo código en
// el mismo equipo, y cambiarlo invalidaría las licencias ya emitidas.
func MachineCode(raw string) string {
	sum := sha256.Sum256([]byte("atta|" + strings.TrimSpace(strings.ToLower(raw))))
	h := strings.ToUpper(hex.EncodeToString(sum[:8]))
	return h[0:4] + "-" + h[4:8] + "-" + h[8:12] + "-" + h[12:16]
}

// NormalizeMachine limpia un código de equipo dictado ("1a2b 3c4d..." → "1A2B-3C4D-...").
func NormalizeMachine(code string) (string, error) {
	c := strings.ToUpper(strings.NewReplacer("-", "", " ", "", ".", "").Replace(code))
	if len(c) != 16 {
		return "", errors.New("el código de equipo debe tener 16 caracteres (XXXX-XXXX-XXXX-XXXX)")
	}
	if _, err := hex.DecodeString(c); err != nil {
		return "", errors.New("el código de equipo solo tiene números y letras de la A a la F")
	}
	return c[0:4] + "-" + c[4:8] + "-" + c[8:12] + "-" + c[12:16], nil
}
