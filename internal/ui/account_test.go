package ui

import (
	"github.com/miguelacaceresrios/arca/internal/install"
	"net/url"
	"strings"
	"testing"
)

func TestAccountPage(t *testing.T) {
	e := newEnv(t, "")
	_, body := e.get("/cuenta")
	if !strings.Contains(body, "Datos del negocio") || !strings.Contains(body, "aún no tiene licencias") || !strings.Contains(body, "¿Cambiaste de computador?") {
		t.Fatalf("cuenta vacía: %s", body)
	}
	// Con una licencia, propone el nombre del negocio de la licencia.
	e.post("/codigos", url.Values{"codigo": {e.code("atta-ferreteria")}})
	_, body = e.get("/cuenta")
	if !strings.Contains(body, `value="Ferretería El Tornillo"`) {
		t.Fatal("no propone el nombre de la licencia")
	}
	if !strings.Contains(body, "Para siempre") {
		t.Fatal("no lista la licencia")
	}
	// Sin nombre no guarda.
	body = e.post("/cuenta", url.Values{"negocio": {"  "}})
	if !strings.Contains(body, "Escribe el nombre del negocio") {
		t.Fatalf("debió pedir el nombre: %s", body)
	}
	e.post("/cuenta", url.Values{"negocio": {"Ferretería  El Tornillo"}, "nit": {"900123"}, "ciudad": {"Cali"}, "correo": {"ana@x.co"}})
	a, saved := e.srv.account()
	if !saved || a.Business != "Ferretería El Tornillo" || a.Line() != "Ferretería El Tornillo, NIT 900123, Cali" {
		t.Fatalf("cuenta guardada: %+v %v", a, saved)
	}
	if got := e.srv.waText("Hola."); !strings.HasSuffix(got, "Mi negocio: Ferretería El Tornillo, NIT 900123, Cali.") {
		t.Fatalf("mensaje: %q", got)
	}
	if body := e.post("/cuenta", url.Values{"negocio": {"X"}, "correo": {"sin-arroba"}}); !strings.Contains(body, "no parece válido") {
		t.Fatal("correo inválido aceptado")
	}
}

func TestAccountEnv(t *testing.T) {
	env := Account{Business: "Ferretería Luz", NIT: "900123456-8", City: " ", Person: "Ana"}.Env()
	got := strings.Join(env, "|")
	for _, w := range []string{"ARCA_NEGOCIO=Ferretería Luz", "ARCA_NIT=900123456-8", "ARCA_CONTACTO=Ana"} {
		if !strings.Contains(got, w) {
			t.Errorf("falta %q en %q", w, got)
		}
	}
	if strings.Contains(got, "ARCA_CIUDAD") || strings.Contains(got, "ARCA_TELEFONO") {
		t.Errorf("no debe mandar campos vacíos: %q", got)
	}
}

func TestMainApp(t *testing.T) {
	if _, ok := mainApp(nil); ok {
		t.Fatal("sin apps no hay programa del negocio")
	}
	apps := map[string]install.Installed{
		"arca":             {ID: "arca", Paid: true},
		"tiquetera":        {ID: "tiquetera"},
		"atta-ferreteria":  {ID: "atta-ferreteria", Paid: true},
		"atta-compraventa": {ID: "atta-compraventa", Paid: true},
	}
	if a, _ := mainApp(apps); a.ID != "atta-compraventa" {
		t.Fatalf("debe elegir el primer programa de pago, eligió %q", a.ID)
	}
	delete(apps, "atta-ferreteria")
	delete(apps, "atta-compraventa")
	if a, _ := mainApp(apps); a.ID != "tiquetera" {
		t.Fatalf("sin programas de pago usa el gratis, eligió %q", a.ID)
	}
}

func TestSuggestApp(t *testing.T) {
	apps := []card{{ID: "atta-ferreteria", Icon: "ferreteria", Paid: true}, {ID: "atta-drogueria", Icon: "drogueria", Paid: true}}
	if got := suggestApp(apps, ""); got != "" {
		t.Fatalf("sin datos no sugiere nada, sugirió %q", got)
	}
	if got := suggestApp(apps, "Droguería San Rafael"); got != "rec-atta-drogueria" {
		t.Fatalf("por el nombre del negocio: %q", got)
	}
	if got := suggestApp(apps, "Panadería Lupita"); got != "" {
		t.Fatalf("un negocio que no encaja no sugiere: %q", got)
	}
	apps[0].Installed, apps[0].Entitled = true, true
	if got := suggestApp(apps, "Droguería San Rafael"); got != "rec-atta-ferreteria" {
		t.Fatalf("manda el programa que ya tiene: %q", got)
	}
}
