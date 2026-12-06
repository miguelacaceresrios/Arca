// Package selfupdate reemplaza el ejecutable de Arca por una versión nueva ya verificada.
//
// Windows no deja sobrescribir un .exe que está corriendo, pero sí renombrarlo. Por eso el
// cambio es: el actual pasa a "arca.exe.anterior", la versión nueva se copia como "arca.exe" y
// se arranca. Si la nueva no responde, Restore deja todo como estaba. La copia anterior se borra
// en el siguiente arranque (Cleanup), cuando ya nadie la está usando.
package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ID es el identificador de Arca en su propio catálogo.
const ID = "arca"

// backupSuffix marca la copia del ejecutable anterior.
const backupSuffix = ".anterior"

// Backup es la ruta donde queda el ejecutable anterior durante un cambio.
func Backup(exe string) string { return exe + backupSuffix }

// Swap pone newExe en el lugar de exe, dejando el actual como respaldo. Si algo falla a mitad,
// deshace lo hecho: nunca queda la ruta de Arca sin ejecutable.
func Swap(exe, newExe string) error {
	if exe == "" || newExe == "" {
		return errors.New("ruta de ejecutable vacía")
	}
	if same(exe, newExe) {
		return errors.New("la versión nueva es el mismo archivo que la actual")
	}
	backup := Backup(exe)
	_ = os.Remove(backup) // restos de un cambio anterior que no se limpió
	if err := os.Rename(exe, backup); err != nil {
		return fmt.Errorf("no se pudo apartar el ejecutable actual: %w", err)
	}
	if err := copyFile(newExe, exe); err != nil {
		if rerr := os.Rename(backup, exe); rerr != nil {
			return fmt.Errorf("no se pudo copiar la versión nueva (%v) ni restaurar la anterior (%v)", err, rerr)
		}
		return fmt.Errorf("no se pudo copiar la versión nueva: %w", err)
	}
	return nil
}

// Restore vuelve a poner el ejecutable anterior (la versión nueva no arrancó).
func Restore(exe string) error {
	backup := Backup(exe)
	if _, err := os.Stat(backup); err != nil {
		return fmt.Errorf("no hay versión anterior para restaurar: %w", err)
	}
	broken := exe + ".fallida"
	_ = os.Remove(broken)
	if err := os.Rename(exe, broken); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(backup, exe); err != nil {
		_ = os.Rename(broken, exe)
		return err
	}
	_ = os.Remove(broken)
	return nil
}

// Cleanup borra la copia anterior y restos de cambios fallidos. Se llama al arrancar.
func Cleanup(exe string) {
	if exe == "" {
		return
	}
	_ = os.Remove(Backup(exe))
	_ = os.Remove(exe + ".fallida")
	_ = os.Remove(exe + ".copiando")
}

// RestartArgs arma los argumentos para la versión nueva: los mismos de ahora, sin -abrir (ya se
// atendió), con la misma dirección (la ventana abierta se reconecta sola) y con -reanudar para
// que no abra otra ventana.
func RestartArgs(args []string, addr string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name := strings.TrimLeft(a, "-")
		key, _, hasValue := strings.Cut(name, "=")
		switch key {
		case "abrir", "dir", "reanudar":
			if !hasValue && key != "reanudar" && i+1 < len(args) {
				i++ // salta el valor separado
			}
			continue
		}
		out = append(out, a)
	}
	return append(out, "-dir", addr, "-reanudar")
}

func same(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// copyFile copia a un temporal junto al destino y renombra, para no dejar un .exe a medias.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".copiando"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// Dir devuelve la carpeta del ejecutable (por comodidad de quien llama).
func Dir(exe string) string { return filepath.Dir(exe) }
