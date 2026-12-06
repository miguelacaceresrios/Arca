//go:build !windows

package platform

import (
	"os"
	"path/filepath"
	"runtime"
)

// Roots devuelve los puntos de montaje donde suelen aparecer las memorias USB.
func Roots() []string {
	var pats []string
	if runtime.GOOS == "darwin" {
		pats = []string{"/Volumes/*"}
	} else {
		u := os.Getenv("USER")
		pats = []string{"/media/" + u + "/*", "/run/media/" + u + "/*", "/media/*", "/mnt/*"}
	}
	var out []string
	for _, p := range pats {
		m, _ := filepath.Glob(p)
		out = append(out, m...)
	}
	return out
}

// CreateShortcut no hace nada fuera de Windows: Arca se vende para Windows.
func CreateShortcut(name, target, args, icon string, desktop bool) error { return nil }

// RemoveShortcut no hace nada fuera de Windows.
func RemoveShortcut(name string) {}
