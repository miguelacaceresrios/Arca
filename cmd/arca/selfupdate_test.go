package main

import (
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/miguelacaceresrios/arca/internal/selfupdate"
)

// buildArca compila este programa con otra versión, como lo haría un release.
func buildArca(t *testing.T, dir, v string) string {
	t.Helper()
	out := filepath.Join(dir, "arca-"+v)
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", out, "-ldflags", "-X main.version="+v, ".")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	return out
}

func versionOf(t *testing.T, exe string) string {
	t.Helper()
	b, err := exec.Command(exe, "-version").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSilentSelfUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("compila Arca dos veces")
	}
	dir := t.TempDir()
	old := buildArca(t, dir, "1.0.0")
	next := buildArca(t, dir, "1.1.0")
	root := t.TempDir()
	exe := filepath.Join(root, "arca.exe")
	copyTo(t, old, exe)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	silentSelfUpdate(log, root, exe, next, "1.1.0")
	if got := versionOf(t, exe); got != "Arca 1.1.0\n" {
		t.Fatalf("después de actualizar: %q", got)
	}
	if v := takeUpdated(root); v != "1.1.0" {
		t.Fatalf("no anotó la actualización: %q", v)
	}
	if takeUpdated(root) != "" {
		t.Fatal("el aviso de actualización debe salir una sola vez")
	}

	// Una versión que no dice lo que promete (dañada o equivocada) no se queda.
	selfupdate.Cleanup(exe)
	bad := buildArca(t, dir, "1.1.9")
	silentSelfUpdate(log, root, exe, bad, "1.2.0")
	if got := versionOf(t, exe); got != "Arca 1.1.0\n" {
		t.Fatalf("no volvió a la anterior: %q", got)
	}
	if readFailed(root) != "1.2.0" {
		t.Fatal("no anotó la versión fallida para no reintentarla")
	}
}

func copyTo(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o755); err != nil {
		t.Fatal(err)
	}
}
