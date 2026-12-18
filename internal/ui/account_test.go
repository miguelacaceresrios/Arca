package ui

import (
	"net/url"
	"strings"
	"testing"
)

func TestAccountPage(t *testing.T) {
	e := newEnv(t, "")
	_, body := e.get("/cuenta")
	if !strings.Contains(body, "Datos del negocio") || !strings.Contains(body, "todavía no tiene licencias") {
		t.Fatalf("cuenta vacía: %s", body)
	}
	// Con una licencia, propone el nombre del negocio de la licencia.
	e.post("/codigos", url.Values{"codigo": {e.code("atta-ferreteria")}})
	_, body = e.get("/cuenta")
	if !strings.Contains(body, `value="Ferretería El Tornillo"`) {
		t.Fatal("no propone el nombre de la licencia")
	}
	if !strings.Contains(body, "No vence") {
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
