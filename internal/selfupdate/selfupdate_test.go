package selfupdate

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSwapRestoreCleanup(t *testing.T) {
	dir := t.TempDir()
	exe, nueva := filepath.Join(dir, "arca.exe"), filepath.Join(dir, "apps", "arca", "0.2.0", "arca.exe")
	os.MkdirAll(filepath.Dir(nueva), 0o755)
	write(t, exe, "v1")
	write(t, nueva, "v2")

	if err := Swap(exe, nueva); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != "v2" || read(t, Backup(exe)) != "v1" || read(t, nueva) != "v2" {
		t.Fatal("el cambio no quedó bien")
	}
	// La nueva no arrancó: vuelve la anterior.
	if err := Restore(exe); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != "v1" {
		t.Fatal("no restauró")
	}
	if err := Restore(exe); err == nil {
		t.Fatal("sin respaldo no hay qué restaurar")
	}
	// Cambio exitoso y limpieza en el siguiente arranque.
	if err := Swap(exe, nueva); err != nil {
		t.Fatal(err)
	}
	Cleanup(exe)
	if _, err := os.Stat(Backup(exe)); !os.IsNotExist(err) {
		t.Fatal("debía borrar el respaldo")
	}
	if read(t, exe) != "v2" {
		t.Fatal("la limpieza tocó el ejecutable")
	}
}

func TestSwapFailureKeepsCurrent(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "arca.exe")
	write(t, exe, "v1")
	if err := Swap(exe, filepath.Join(dir, "no-existe.exe")); err == nil {
		t.Fatal("debía fallar")
	}
	if read(t, exe) != "v1" {
		t.Fatal("un cambio fallido no debe dejar a Arca sin ejecutable")
	}
	if err := Swap(exe, exe); err == nil {
		t.Fatal("mismo archivo")
	}
}

func TestRestartArgs(t *testing.T) {
	got := RestartArgs([]string{"-datos", `C:\x`, "-abrir", "atta", "-dir=127.0.0.1:1", "-catalogo", "", "--reanudar", "-sin-ventana"}, "127.0.0.1:47790")
	want := []string{"-datos", `C:\x`, "-catalogo", "", "-sin-ventana", "-dir", "127.0.0.1:47790", "-reanudar"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}
