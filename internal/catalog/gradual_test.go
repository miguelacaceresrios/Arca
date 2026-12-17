package catalog

import (
	"fmt"
	"testing"
)

func TestGradualAutoFor(t *testing.T) {
	a := App{ID: "atta-ferreteria", Version: "1.2.0"}
	if !a.AutoFor("AAAA-BBBB-CCCC-DDDD") {
		t.Fatal("sin etapas debe llegarle a todos")
	}
	a.Gradual = &Gradual{Percent: 0, Machines: []string{"aaaa-bbbb-cccc-dddd"}}
	if !a.AutoFor("AAAA-BBBB-CCCC-DDDD") || a.AutoFor("1111-2222-3333-4444") {
		t.Fatal("con 0 %% solo les llega a los equipos de la lista")
	}
	// El porcentaje se cumple más o menos y subirlo nunca le quita la versión a nadie.
	got := map[int]map[string]bool{}
	for _, p := range []int{10, 50, 100} {
		a.Gradual = &Gradual{Percent: p}
		got[p] = map[string]bool{}
		for i := 0; i < 2000; i++ {
			m := fmt.Sprintf("%04X-%04X-0000-0000", i, i*7)
			if a.AutoFor(m) {
				got[p][m] = true
			}
		}
	}
	if n := len(got[10]); n < 140 || n > 260 {
		t.Fatalf("10 %% le llegó a %d de 2000", n)
	}
	if n := len(got[50]); n < 900 || n > 1100 {
		t.Fatalf("50 %% le llegó a %d de 2000", n)
	}
	for m := range got[10] {
		if !got[50][m] {
			t.Fatal("subir de 10 a 50 %% dejó por fuera a alguien que ya la tenía")
		}
	}
	if len(got[100]) != 2000 {
		t.Fatal("100 %% debe llegarle a todos")
	}
	c := Catalog{V: 1, Apps: []App{{ID: "x", Name: "X", Version: "1.0.0", Gradual: &Gradual{Percent: 140}}}}
	if c.Validate() == nil {
		t.Fatal("aceptó un porcentaje de 140")
	}
}
