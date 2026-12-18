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
