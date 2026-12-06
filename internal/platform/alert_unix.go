//go:build !windows

package platform

import (
	"fmt"
	"os"
)

// Alert escribe el mensaje en la salida de errores.
func Alert(title, msg string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
}
