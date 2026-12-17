// arca-lic es la herramienta del vendedor: emite códigos de Arca y arma el catálogo firmado.
//
//	arca-lic init                     crea la llave privada (o usa la de Atta: es la misma)
//	arca-lic publica                  muestra la llave pública
//	arca-lic emitir -equipo ... -cliente ... -apps atta-ferreteria,cicada
//	arca-lic verificar -codigo ARCA1....
//	arca-lic empaquetar -carpeta dist/atta -salida paquetes/atta-0.2.0-windows-amd64.zip
//	arca-lic catalogo -fuente catalogo-fuente.json -paquetes paquetes
package main

import (
	"archive/zip"
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/miguelacaceresrios/arca/internal/catalog"
	"github.com/miguelacaceresrios/arca/internal/license"
)

// Encabezados de la llave privada. La de Atta sirve tal cual: así un código vale en los dos.
var keyHeaders = []string{"ARCA-PRIVATE-KEY", "ATTA-PRIVATE-KEY"}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmds := map[string]func([]string) error{
		"init": cmdInit, "publica": cmdPublic, "emitir": cmdIssue, "reemitir": cmdReissue, "verificar": cmdVerify,
		"empaquetar": cmdPack, "catalogo": cmdCatalog,
	}
	fn, ok := cmds[os.Args[1]]
	if !ok {
		usage()
		os.Exit(2)
	}
	if err := fn(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `arca-lic — códigos y catálogo de Arca

  arca-lic init       [-llave arca-privada.key]
  arca-lic publica    [-llave arca-privada.key]
  arca-lic emitir     -equipo XXXX-XXXX-XXXX-XXXX -cliente "Nombre" -apps atta-ferreteria,cicada
                      [-nit 900123456] [-vence AAAA-MM-DD] [-llave arca-privada.key] [-registro <archivo.csv>]
  arca-lic reemitir   -buscar <cliente, NIT o código> -equipo XXXX-XXXX-XXXX-XXXX [-llave ...] [-registro ...]
                      el cliente cambió o formateó el equipo: mismo cliente, NIT, apps y vencimiento
  arca-lic verificar  -codigo "ARCA1...." [-publica <base64>]
  arca-lic empaquetar -carpeta <carpeta con la app> -salida <archivo.zip>
  arca-lic catalogo   -fuente catalogo-fuente.json -paquetes <carpeta con los .zip> [-llave arca-privada.key]
                      [-porcentaje 0-100] [-equipos XXXX-...,YYYY-...]   actualización por etapas

Lo emitido se anota en licencias-emitidas.csv, junto a la llave (respáldalos juntos).
La llave privada vale plata: con ella cualquiera emite códigos. Nunca la subas a git.
Si ya tienes atta-privada.key, úsala (-llave atta-privada.key): Arca y Atta comparten llave.
`)
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	path := fs.String("llave", "arca-privada.key", "archivo donde guardar la llave privada")
	fs.Parse(args)
	if _, err := os.Stat(*path); err == nil {
		return fmt.Errorf("%s ya existe; no la sobrescribo", *path)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	content := "# Llave privada de Arca y Atta. NO la compartas ni la subas a git.\n" +
		keyHeaders[0] + " " + base64.StdEncoding.EncodeToString(priv.Seed()) + "\n"
	if err := os.WriteFile(*path, []byte(content), 0o600); err != nil {
		return err
	}
	fmt.Printf("Llave privada creada en %s\n\nLlave pública (compila Arca y Atta con ella):\n%s\n",
		*path, base64.StdEncoding.EncodeToString(pub))
	return nil
}

func loadKey(path string) (ed25519.PrivateKey, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("no pude abrir la llave privada (%w); créala con: arca-lic init", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		for _, h := range keyHeaders {
			if rest, ok := strings.CutPrefix(line, h+" "); ok {
				seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
				if err != nil || len(seed) != ed25519.SeedSize {
					return nil, errors.New("la llave privada está dañada")
				}
				return ed25519.NewKeyFromSeed(seed), nil
			}
		}
	}
	return nil, errors.New("el archivo no contiene una llave privada de Arca ni de Atta")
}

func cmdPublic(args []string) error {
	fs := flag.NewFlagSet("publica", flag.ExitOnError)
	path := fs.String("llave", "arca-privada.key", "llave privada")
	fs.Parse(args)
	priv, err := loadKey(*path)
	if err != nil {
		return err
	}
	fmt.Println(base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
	return nil
}

// registryFor es dónde se anota lo emitido: si no se dice, junto a la llave, para respaldar las dos cosas juntas.
func registryFor(reg, key string) string {
	if reg != "" {
		return reg
	}
	return filepath.Join(filepath.Dir(key), "licencias-emitidas.csv")
}

var registryHeader = []string{"emitida", "id", "cliente", "nit", "equipo", "apps", "vence"}

func cmdIssue(args []string) error {
	fs := flag.NewFlagSet("emitir", flag.ExitOnError)
	path := fs.String("llave", "arca-privada.key", "llave privada")
	machine := fs.String("equipo", "", "código del equipo (lo muestra Arca en Códigos)")
	customer := fs.String("cliente", "", "nombre del cliente o negocio")
	apps := fs.String("apps", "", "apps separadas por coma (atta-ferreteria, atta-compraventa, cicada...)")
	nit := fs.String("nit", "", "NIT o cédula del cliente (opcional)")
	expires := fs.String("vence", "", "fecha de vencimiento AAAA-MM-DD (vacío: no vence)")
	reg := fs.String("registro", "", "archivo donde anotar lo emitido (por defecto, licencias-emitidas.csv junto a la llave)")
	fs.Parse(args)
	var list []string
	for _, a := range strings.Split(*apps, ",") {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			list = append(list, a)
		}
	}
	return issue(*path, registryFor(*reg, *path), license.License{Customer: strings.TrimSpace(*customer), NIT: strings.TrimSpace(*nit),
		Machine: strings.TrimSpace(*machine), Expires: *expires, Apps: list})
}

func issue(keyPath, reg string, l license.License) error {
	priv, err := loadKey(keyPath)
	if err != nil {
		return err
	}
	l.Issued = time.Now().Format("2006-01-02")
	code, err := license.Sign(priv, l)
	if err != nil {
		return err
	}
	parsed, _ := license.Parse(priv.Public().(ed25519.PublicKey), code)
	if err := appendCSV(reg, registryHeader,
		[]string{parsed.Issued, parsed.ID, parsed.Customer, parsed.NIT, parsed.Machine, strings.Join(parsed.Apps, " "), parsed.Expires}); err != nil {
		return fmt.Errorf("el código se generó pero no se pudo anotar en %s: %w", reg, err)
	}
	fmt.Printf("Código %s para %s (equipo %s, apps: %s)\nAnotado en %s\n\n%s\n", parsed.ID, parsed.Customer, parsed.Machine,
		strings.Join(parsed.Apps, ", "), reg, code)
	return nil
}

// fold pasa a minúsculas y quita tildes: "Droguería" se encuentra buscando "drogueria".
func fold(s string) string {
	return strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n").Replace(strings.ToLower(s))
}

// cmdReissue saca el código para el equipo nuevo de un cliente que ya compró (formateó o cambió de PC):
// busca su última licencia en el registro y la repite con el código del equipo nuevo.
func cmdReissue(args []string) error {
	fs := flag.NewFlagSet("reemitir", flag.ExitOnError)
	path := fs.String("llave", "arca-privada.key", "llave privada")
	find := fs.String("buscar", "", "cliente, NIT, id del código o código del equipo viejo")
	machine := fs.String("equipo", "", "código del equipo NUEVO")
	reg := fs.String("registro", "", "registro de lo emitido (por defecto, junto a la llave)")
	fs.Parse(args)
	q := fold(strings.TrimSpace(*find))
	if q == "" || strings.TrimSpace(*machine) == "" {
		return errors.New("usa: arca-lic reemitir -buscar <cliente o NIT> -equipo XXXX-XXXX-XXXX-XXXX")
	}
	regPath := registryFor(*reg, *path)
	f, err := os.Open(regPath)
	if err != nil {
		return fmt.Errorf("no pude abrir el registro %s: %w", regPath, err)
	}
	rows, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil {
		return fmt.Errorf("registro dañado %s: %w", regPath, err)
	}
	// La última fila de cada cliente es la vigente; se agrupa por cliente+NIT.
	last := map[string][]string{}
	var order []string
	for i, r := range rows {
		if i == 0 || len(r) < 7 {
			continue
		}
		hay := fold(strings.Join(r[1:5], " "))
		if !strings.Contains(hay, q) {
			continue
		}
		k := strings.ToLower(r[2] + "|" + r[3])
		if _, ok := last[k]; !ok {
			order = append(order, k)
		}
		last[k] = r
	}
	switch len(order) {
	case 0:
		return fmt.Errorf("no hay nada emitido que coincida con %q en %s", *find, regPath)
	case 1:
	default:
		msg := fmt.Sprintf("%q coincide con %d clientes; sé más específico (usa el NIT o el id):\n", *find, len(order))
		for _, k := range order {
			r := last[k]
			msg += fmt.Sprintf("  %s  %s  NIT %s  apps %s\n", r[1], r[2], r[3], r[5])
		}
		return errors.New(strings.TrimRight(msg, "\n"))
	}
	r := last[order[0]]
	if strings.EqualFold(r[4], strings.TrimSpace(*machine)) {
		return fmt.Errorf("%s ya tiene un código para ese equipo (%s)", r[2], r[1])
	}
	fmt.Printf("Reemitiendo para %s (antes en el equipo %s)\n", r[2], r[4])
	return issue(*path, regPath, license.License{Customer: r[2], NIT: r[3], Machine: strings.TrimSpace(*machine),
		Expires: r[6], Apps: strings.Fields(r[5])})
}

func appendCSV(path string, header, row []string) error {
	_, statErr := os.Stat(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if errors.Is(statErr, os.ErrNotExist) {
		_ = w.Write(header)
	}
	_ = w.Write(row)
	w.Flush()
	return w.Error()
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verificar", flag.ExitOnError)
	code := fs.String("codigo", "", "código ARCA1....")
	pubB64 := fs.String("publica", license.PublicKeyB64, "llave pública")
	fs.Parse(args)
	pub, err := license.DecodePublicKey(*pubB64)
	if err != nil {
		return err
	}
	l, err := license.Parse(pub, *code)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(l, "", "  ")
	fmt.Println("Firma válida.")
	fmt.Println(string(b))
	return nil
}

// cmdPack arma el .zip de una app con rutas en orden y sin enlaces, para que el mismo contenido
// dé siempre el mismo archivo.
func cmdPack(args []string) error {
	fs := flag.NewFlagSet("empaquetar", flag.ExitOnError)
	dir := fs.String("carpeta", "", "carpeta con los archivos de la app")
	out := fs.String("salida", "", "archivo .zip a crear")
	fs.Parse(args)
	if *dir == "" || *out == "" {
		return errors.New("usa -carpeta y -salida")
	}
	var files []string
	err := filepath.WalkDir(*dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s es un enlace; copia el archivo real", p)
		}
		if d.Type().IsRegular() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("la carpeta está vacía")
	}
	sort.Strings(files)
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, p := range files {
		rel, _ := filepath.Rel(*dir, p)
		h := &zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Deflate, Modified: stamp}
		h.SetMode(0o755)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Printf("%s (%d archivos)\n", *out, len(files))
	return nil
}

// cmdCatalog completa el SHA-256 y el tamaño de cada paquete a partir de los .zip y firma el
// catálogo. La fuente es el mismo JSON del catálogo sin esos dos campos.
func cmdCatalog(args []string) error {
	fs := flag.NewFlagSet("catalogo", flag.ExitOnError)
	src := fs.String("fuente", "catalogo-fuente.json", "catálogo sin hashes")
	dir := fs.String("paquetes", "paquetes", "carpeta con los .zip; ahí se escriben catalogo.json y catalogo.sig")
	path := fs.String("llave", "arca-privada.key", "llave privada")
	pct := fs.Int("porcentaje", -1, "actualización por etapas: parte de los equipos (0-100) a los que les llega sola; -1 deja lo de la fuente")
	machines := fs.String("equipos", "", "con -porcentaje: equipos que la reciben siempre, separados por coma")
	fs.Parse(args)
	priv, err := loadKey(*path)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(*src)
	if err != nil {
		return err
	}
	var c catalog.Catalog
	if err := json.Unmarshal(b, &c); err != nil {
		return fmt.Errorf("%s: %w", *src, err)
	}
	if c.V == 0 {
		c.V = 1
	}
	c.Published = time.Now().Format(time.RFC3339)
	if *pct >= 0 {
		var ms []string
		for _, m := range strings.Split(*machines, ",") {
			if m = strings.TrimSpace(m); m != "" {
				ms = append(ms, m)
			}
		}
		for i := range c.Apps {
			if *pct >= 100 && len(ms) == 0 {
				c.Apps[i].Gradual = nil
			} else {
				c.Apps[i].Gradual = &catalog.Gradual{Percent: *pct, Machines: ms}
			}
		}
	}
	for i := range c.Apps {
		for plat, p := range c.Apps[i].Packages {
			sum, size, err := hashFile(filepath.Join(*dir, filepath.Base(p.File)))
			if err != nil {
				return fmt.Errorf("%s (%s): %w", c.Apps[i].ID, plat, err)
			}
			p.SHA256, p.Size = sum, size
			c.Apps[i].Packages[plat] = p
		}
	}
	if err := c.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(*dir, catalog.File), data, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*dir, catalog.SigFile), []byte(catalog.Sign(priv, data)+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("Catálogo firmado en %s con %d apps.\n", *dir, len(c.Apps))
	fmt.Println("Para la USB: copia esa carpeta como ArcaPaquetes en la raíz de la memoria.")
	fmt.Println("Para internet: gh release upload catalogo <carpeta>/* --clobber -R miguelacaceresrios/arca")
	return nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
