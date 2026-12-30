package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/testkit"
)

// Una oferta solo para la boutique tacha ese precio y no el de los demás, y lleva su clave al WhatsApp.
func TestPromoForOneProgram(t *testing.T) {
	e := newEnv(t, "")
	e.repo.Cat.Contact = &catalog.Contact{WhatsApp: "573001234567"}
	e.repo.Cat.Promos = []catalog.Promo{{Badge: "-50%", Title: "Boutique: Día de la Madre", Text: "Solo boutique.",
		Percent: 50, Apps: []string{"atta-boutique"}, Tag: "MAD27"}}
	zip := testkit.Zip(t, map[string]string{"atta.exe": "pos"})
	e.repo.Add(t, catalog.App{ID: "atta-ferreteria", Name: "Ferretería", Description: "x", Paid: true, Version: "0.2.0", Price: "$800.000 · pago único"}, "atta.exe", zip)
	e.repo.Add(t, catalog.App{ID: "atta-boutique", Name: "Boutique", Description: "x", Paid: true, Version: "0.2.0", Price: "$600.000 · pago único"}, "atta.exe", zip)
	e.srv.Refresh(context.Background())
	_, body := e.get("/")
	must(t, body, "Boutique: Día de la Madre", "$300.000", "MAD27")
	if strings.Contains(body, "$400.000") {
		t.Fatal("tachó la ferretería con una oferta que es solo de la boutique")
	}
}
