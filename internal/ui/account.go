package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/miguelacaceresrios/arca/internal/selfupdate"
)

// Account son los datos del negocio del cliente. Viven solo en este equipo (cuenta.json) y se
// reutilizan en los mensajes de compra y soporte para no tener que repetirlos.
type Account struct {
	Business string `json:"negocio"`
	NIT      string `json:"nit,omitempty"`
	Person   string `json:"contacto,omitempty"`
	Phone    string `json:"telefono,omitempty"`
	City     string `json:"ciudad,omitempty"`
	Email    string `json:"correo,omitempty"`
}

func (a Account) Empty() bool { return a == Account{} }

// Initials son las dos letras del círculo del perfil ("Ferretería El Tornillo" → "FE").
func (a Account) Initials() string {
	var out []rune
	for _, w := range strings.Fields(a.Business) {
		r := []rune(w)
		out = append(out, []rune(strings.ToUpper(string(r[0])))...)
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// FirstName es el primer nombre de la persona de contacto, para saludarla.
func (a Account) FirstName() string {
	if f := strings.Fields(a.Person); len(f) > 0 {
		return f[0]
	}
	return ""
}

// Line resume la cuenta para un mensaje: "Ferretería El Tornillo, NIT 900…, Cali".
func (a Account) Line() string {
	var parts []string
	if a.Business != "" {
		parts = append(parts, a.Business)
	}
	if a.NIT != "" {
		parts = append(parts, "NIT "+a.NIT)
	}
	if a.City != "" {
		parts = append(parts, a.City)
	}
	return strings.Join(parts, ", ")
}

func (s *Server) accountPath() string { return filepath.Join(s.cfg.Root, "cuenta.json") }

// account lee los datos guardados; si no hay, propone el nombre y NIT de la primera licencia.
func (s *Server) account() (Account, bool) {
	var a Account
	if b, err := os.ReadFile(s.accountPath()); err == nil && json.Unmarshal(b, &a) == nil {
		return a, true
	}
	if ent, err := s.wallet.Entitlements(s.cfg.PublicKey, s.cfg.Machine, s.cfg.Now()); err == nil && len(ent.Valid) > 0 {
		a.Business, a.NIT = ent.Valid[0].Customer, ent.Valid[0].NIT
	}
	return a, false
}

func (s *Server) saveAccount(a Account) error {
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.accountPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.accountPath())
}

// waText arma el mensaje de WhatsApp agregando los datos del negocio, si los hay.
func (s *Server) waText(msg string) string {
	if a, saved := s.account(); saved && a.Line() != "" {
		msg += " Mi negocio: " + a.Line() + "."
	}
	return msg
}

type accountApp struct {
	Name, Version, Installed, Status string
	Paid, OK                         bool
}

type accountLicense struct {
	ID, Issued, Expires, Customer string
	Apps                          []string
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request) {
	a, saved := s.account()
	s.renderAccount(w, a, saved, "")
}

func (s *Server) renderAccount(w http.ResponseWriter, a Account, saved bool, errMsg string) {
	names := s.names()
	ent, _ := s.wallet.Entitlements(s.cfg.PublicKey, s.cfg.Machine, s.cfg.Now())
	covered := map[string]string{} // app → "No vence" o fecha
	var lics []accountLicense
	for _, l := range ent.Valid {
		var apps []string
		for _, id := range l.Apps {
			n := names[id]
			if n == "" {
				n = id
			}
			apps = append(apps, n)
			if prev, ok := covered[id]; !ok || prev != "" && (l.Expires == "" || l.Expires > prev) {
				covered[id] = l.Expires
			}
		}
		lics = append(lics, accountLicense{ID: l.ID, Issued: l.Issued, Expires: l.Expires, Customer: l.Customer, Apps: apps})
	}
	var apps []accountApp
	installed, _ := s.mgr.List()
	for id, in := range installed {
		if id == selfupdate.ID {
			continue
		}
		v := accountApp{Name: in.Name, Version: in.Version, Installed: dateOnly(in.InstalledAt), Paid: in.Paid, OK: true, Status: "Gratis"}
		if in.Paid {
			if exp, ok := covered[id]; ok {
				v.Status = "Activa · no vence"
				if exp != "" {
					v.Status = "Activa hasta el " + exp
				}
			} else {
				v.OK, v.Status = false, "Sin código en este equipo"
			}
		}
		apps = append(apps, v)
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })

	s.mu.Lock()
	contact := s.contact
	s.mu.Unlock()
	active := 0
	for _, ap := range apps {
		if ap.Paid && ap.OK {
			active++
		}
	}
	data := map[string]any{"Page": "cuenta", "Active": active, "Acc": a, "Saved": saved, "Error": errMsg, "Apps": apps, "Licenses": lics,
		"Machine": s.cfg.Machine, "Contact": contact}
	if contact != nil && contact.WhatsApp != "" {
		base := "https://wa.me/" + contact.WhatsApp + "?text="
		data["WaExtra"] = base + url.QueryEscape(s.waText("Hola, quiero usar mi programa en otro equipo. El código de mi equipo principal es "+s.cfg.Machine+"."))
		data["WaHelp"] = base + url.QueryEscape(s.waText("Hola, necesito ayuda con Arca. El código de mi equipo es "+s.cfg.Machine+"."))
		data["WaRenew"] = base + url.QueryEscape(s.waText("Hola, quiero renovar o revisar mis licencias. El código de mi equipo es "+s.cfg.Machine+"."))
	}
	s.render(w, "account", data)
}

func dateOnly(ts string) string {
	if len(ts) >= 10 {
		return ts[:10]
	}
	return ts
}

var errAccount = errors.New("cuenta")

func (s *Server) accountSave(w http.ResponseWriter, r *http.Request) {
	clean := func(k string, max int) (string, error) {
		v := strings.Join(strings.Fields(r.FormValue(k)), " ")
		if utf8.RuneCountInString(v) > max {
			return "", errAccount
		}
		return v, nil
	}
	var a Account
	var err error
	for _, f := range []struct {
		dst *string
		key string
		max int
	}{{&a.Business, "negocio", 80}, {&a.NIT, "nit", 20}, {&a.Person, "contacto", 60}, {&a.Phone, "telefono", 20}, {&a.City, "ciudad", 40}, {&a.Email, "correo", 80}} {
		if *f.dst, err = clean(f.key, f.max); err != nil {
			s.renderAccount(w, a, false, "Algún dato es demasiado largo. Revísalo y vuelve a guardar.")
			return
		}
	}
	if a.Business == "" {
		s.renderAccount(w, a, false, "Escribe el nombre del negocio.")
		return
	}
	if a.Email != "" && !strings.Contains(a.Email, "@") {
		s.renderAccount(w, a, false, "El correo no parece válido. Ejemplo: ana@gmail.com")
		return
	}
	if err := s.saveAccount(a); err != nil {
		s.renderAccount(w, a, false, "No se pudo guardar: "+friendly(err))
		return
	}
	s.setFlash("ok", "Listo, guardamos los datos de "+a.Business+". Irán solos en tus mensajes de compra y soporte.")
	back(w, r, "/cuenta")
}
