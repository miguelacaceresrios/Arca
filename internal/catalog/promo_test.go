package catalog

import (
	"testing"
	"time"
)

func TestPromoActive(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02 15:04", s); return d }
	var none *Promo
	if none.Active(day("2027-01-01 10:00")) {
		t.Fatal("promo nil no debe mostrarse")
	}
	p := &Promo{Badge: "-15%", Title: "x", Text: "y", Until: "2027-01-31"}
	if !p.Active(day("2027-01-31 23:59")) {
		t.Fatal("el último día todavía se muestra")
	}
	if p.Active(day("2027-02-01 00:00")) {
		t.Fatal("al día siguiente ya no")
	}
	if !(&Promo{Badge: "a", Title: "b", Text: "c"}).Active(day("2030-01-01 00:00")) {
		t.Fatal("sin fecha se muestra siempre")
	}
}

func TestPromoValidate(t *testing.T) {
	for _, p := range []*Promo{
		{Title: "b", Text: "c"},
		{Badge: "a", Title: "b", Text: "c", Until: "31/01/2027"},
		{Badge: "demasiado largo aquí", Title: "b", Text: "c"},
	} {
		c := &Catalog{V: 1, Promo: p}
		if c.Validate() == nil {
			t.Fatalf("debió rechazar %+v", p)
		}
	}
	if err := (&Catalog{V: 1, Promo: &Promo{Badge: "-15%", Title: "b", Text: "c", Until: "2027-01-31"}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPromoAgenda(t *testing.T) {
	day := func(s string) time.Time {
		v, _ := time.ParseInLocation("2006-01-02", s, time.Local)
		return v.Add(12 * time.Hour)
	}
	c := &Catalog{V: 1,
		Promo: &Promo{Badge: "-15%", Title: "vieja", Text: "x"},
		Promos: []Promo{
			{Badge: "-15%", Title: "Lanzamiento", Text: "x", Until: "2027-01-31", Tag: "ENE27"},
			{Badge: "-10%", Title: "Febrero", Text: "x", From: "2027-02-01", Until: "2027-02-21"},
			{Badge: "-15%", Title: "Madres", Text: "x", From: "2027-04-12", Until: "2027-04-30", Apps: []string{"atta-boutique"}},
		}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for d, want := range map[string]string{"2027-01-31": "Lanzamiento", "2027-02-01": "Febrero", "2027-02-22": "", "2027-04-12": "Madres", "2027-05-01": ""} {
		got := ""
		if p := c.PromoAt(day(d)); p != nil {
			got = p.Title
		}
		if got != want {
			t.Errorf("%s: muestra %q, quería %q", d, got, want)
		}
	}
	m := c.PromoAt(day("2027-04-20"))
	if !m.For("atta-boutique") || m.For("atta-ferreteria") {
		t.Error("la promo de la boutique no debe tachar otros programas")
	}
	if !(&Promo{}).For("lo-que-sea") {
		t.Error("una promo sin programas aplica a todos")
	}
	// Sin agenda sigue valiendo la oferta suelta.
	if p := (&Catalog{Promo: c.Promo}).PromoAt(day("2027-03-01")); p == nil || p.Title != "vieja" {
		t.Error("sin agenda debe mostrar la promo suelta")
	}
	for _, bad := range []Promo{
		{Badge: "a", Title: "b", Text: "c", From: "2027-03-01", Until: "2027-02-01"},
		{Badge: "a", Title: "b", Text: "c", Tag: "ene 27"},
		{Badge: "a", Title: "b", Text: "c", From: "1/2/2027"},
		{Badge: "a", Title: "b", Text: "c", Apps: []string{"Mal ID"}},
	} {
		if (&Catalog{V: 1, Promos: []Promo{bad}}).Validate() == nil {
			t.Errorf("debió rechazar %+v", bad)
		}
	}
}
