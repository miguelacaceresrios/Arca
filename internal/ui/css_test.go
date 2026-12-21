package ui

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestCSSIntact frena la publicación si arca.css tiene una regla rota: llaves que no cierran o
// un pedazo de declaración suelto («color: x; }» sin selector), que el navegador trata como
// parte del selector siguiente y deja esa regla sin efecto (así se perdió la marca ARCA).
func TestCSSIntact(t *testing.T) {
	b, err := os.ReadFile("static/arca.css")
	if err != nil {
		t.Fatal(err)
	}
	css := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(b), "")
	depth, start, line := 0, 0, 1
	for i, ch := range css {
		switch ch {
		case '\n':
			line++
		case '{':
			if depth == 0 {
				if sel := strings.TrimSpace(css[start:i]); strings.Contains(sel, ";") && !strings.HasPrefix(sel, "@") {
					t.Errorf("línea %d: hay una declaración suelta antes de una regla: %.80q", line, sel)
				}
			}
			depth++
		case '}':
			depth--
			if depth < 0 {
				t.Fatalf("línea %d: sobra una llave de cierre", line)
			}
			if depth == 0 {
				start = i + 1
			}
		}
	}
	if depth != 0 {
		t.Fatalf("faltan %d llaves de cierre", depth)
	}
}
