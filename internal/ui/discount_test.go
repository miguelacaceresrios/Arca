package ui

import "testing"

func TestDiscounted(t *testing.T) {
	for _, c := range []struct {
		in   string
		pct  int
		want string
	}{
		{"$1.500.000 · pago único", 15, "$1.275.000"},
		{"$600.000", 10, "$540.000"},
		{"$999", 15, "$1.000"},
		{"Pago único · sin mensualidad", 15, ""},
		{"$1.500.000", 0, ""},
	} {
		if got := discounted(c.in, c.pct); got != c.want {
			t.Errorf("discounted(%q, %d) = %q, quiero %q", c.in, c.pct, got, c.want)
		}
	}
}
