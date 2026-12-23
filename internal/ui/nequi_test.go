package ui

import (
	"context"
	"testing"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/testkit"
)

func TestPayByNequi(t *testing.T) {
	e := newEnv(t, "")
	e.repo.Cat.Contact = &catalog.Contact{WhatsApp: "573001234567", Nequi: "3001234567"}
	e.repo.Add(t, catalog.App{ID: "atta-ferreteria", Name: "Atta Ferretería", Description: "Punto de venta.", Paid: true, Version: "0.2.0"},
		"atta.exe", testkit.Zip(t, map[string]string{"atta.exe": "pos"}))
	e.srv.Refresh(context.Background())
	_, body := e.get("/")
	must(t, body, "Paga por Nequi", "300 123 4567", "Ya pagué: enviar comprobante", "pagu%C3%A9&#43;por&#43;Nequi")
}

func TestNequiValidated(t *testing.T) {
	c := catalog.Catalog{V: 1, Contact: &catalog.Contact{Nequi: "12345"}}
	if err := c.Validate(); err == nil {
		t.Fatal("un Nequi de 5 números no debería pasar")
	}
}
