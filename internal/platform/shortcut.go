package platform

import (
	"fmt"
	"strings"
)

type shortcutError struct {
	err error
	out string
}

func (e *shortcutError) Error() string {
	return fmt.Sprintf("no se pudo crear el acceso directo: %v %s", e.err, e.out)
}

// safeFileName quita los caracteres que Windows no acepta en un nombre de archivo.
func safeFileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, s)
	s = strings.Trim(strings.TrimSpace(s), ".")
	if s == "" {
		s = "App"
	}
	return s
}
