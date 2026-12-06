package platform

import "testing"

func TestSafeFileName(t *testing.T) {
	for in, want := range map[string]string{"Atta Ferretería": "Atta Ferretería", `a<b>:c"/d\e|f?g*`: "abcdefg", "..": "App", " x. ": "x"} {
		if got := safeFileName(in); got != want {
			t.Errorf("%q → %q, quería %q", in, got, want)
		}
	}
}
