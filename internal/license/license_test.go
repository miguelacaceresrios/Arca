package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func day(s string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02", s, time.Local)
	return t
}

// El código de equipo debe ser idéntico al de Atta en el mismo equipo.
func TestMachineCodeMatchesAtta(t *testing.T) {
	if got := MachineCode("guid-de-prueba"); got != "DD6C-A481-17F7-85F1" {
		t.Fatalf("el código de equipo cambió: %s", got)
	}
}

func TestDevKey(t *testing.T) {
	if _, err := PublicKey(); err != nil || !IsDevKey() {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../../dev/licencia-dev.key")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "-PRIVATE-KEY ") {
		t.Fatal("llave de desarrollo sin encabezado")
	}
}

func TestSignAndValidate(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	machine := MachineCode("guid")
	code, err := Sign(priv, License{Customer: "Tienda", Machine: strings.ToLower(machine), Issued: "2026-11-19",
		Apps: []string{"atta-ferreteria", "cicada"}, Expires: "2027-11-19"})
	if err != nil || !strings.HasPrefix(code, "ARCA1.") {
		t.Fatalf("%q %v", code, err)
	}
	l, err := Validate(pub, code[:20]+"\n "+code[20:], machine, day("2027-01-01"))
	if err != nil || !l.Covers("cicada") || l.Covers("mycena") || l.Edition != "-" {
		t.Fatalf("%v %+v", err, l)
	}
	if _, err := Validate(pub, code, machine, day("2027-11-20")); err == nil || !strings.Contains(err.Error(), "venció") {
		t.Fatalf("vencido: %v", err)
	}
	if _, err := Validate(pub, code, MachineCode("otro"), day("2027-01-01")); err == nil {
		t.Fatal("otro equipo")
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := Parse(other, code); err == nil {
		t.Fatal("otra llave")
	}
	if _, err := Parse(pub, "ATTA1"+strings.TrimPrefix(code, "ARCA1")); err == nil {
		t.Fatal("las claves ATTA1 son de Atta, no de Arca")
	}
	for _, bad := range []License{
		{Customer: "", Machine: machine, Issued: "2026-11-19", Apps: []string{"x"}},
		{Customer: "T", Machine: machine, Issued: "2026-11-19"},
		{Customer: "T", Machine: machine, Issued: "2026-11-19", Apps: []string{"Atta Ferretería"}},
		{Customer: "T", Machine: "nope", Issued: "2026-11-19", Apps: []string{"x"}},
		{Customer: "T", Machine: machine, Issued: "2026-11-19", Apps: []string{"x"}, Expires: "mañana"},
	} {
		if _, err := Sign(priv, bad); err == nil {
			t.Fatalf("debía fallar: %+v", bad)
		}
	}
}

func TestWallet(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	machine := MachineCode("guid")
	w := Wallet{Path: filepath.Join(t.TempDir(), "sub", "licencias.txt")}
	sign := func(exp string, apps ...string) string {
		c, err := Sign(priv, License{Customer: "Tienda", Machine: machine, Issued: "2026-11-19", Apps: apps, Expires: exp})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if e, err := w.Entitlements(pub, machine, day("2027-01-01")); err != nil || len(e.Apps) != 0 {
		t.Fatalf("vacío: %v", err)
	}
	a := sign("2027-06-01", "atta-ferreteria")
	b := sign("", "atta-ferreteria", "cicada")
	for _, c := range []string{a, b, a} { // repetido: no se duplica
		if _, err := w.Add(pub, c, machine, day("2027-01-01")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Add(pub, sign("", "x")[:30], machine, day("2027-01-01")); err == nil {
		t.Fatal("código dañado no se guarda")
	}
	codes, _ := w.Codes()
	if len(codes) != 2 {
		t.Fatalf("códigos: %d", len(codes))
	}
	e, _ := w.Entitlements(pub, machine, day("2027-01-01"))
	if !e.Has("cicada") || e.Apps["atta-ferreteria"].Expires != "" || e.Has("mycena") {
		t.Fatalf("%+v", e.Apps)
	}
	// Con otro código de equipo (disco clonado a otro PC) nada sirve.
	e, _ = w.Entitlements(pub, MachineCode("otro"), day("2027-01-01"))
	if len(e.Apps) != 0 || len(e.Invalid) != 2 {
		t.Fatalf("otro equipo: %+v", e)
	}
}
