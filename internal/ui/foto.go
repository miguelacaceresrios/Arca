package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // para leer fotos .png
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// Foto de perfil: se guarda recortada en cuadrado y achicada (photoSize px) como JPEG en la
// carpeta de Arca. Al volver a codificarla se pierden los metadatos de la cámara (ubicación GPS,
// modelo del teléfono), que no tienen por qué quedarse en el equipo.

const (
	photoSize     = 256
	photoMaxBytes = 8 << 20 // fotos de teléfono: hasta 8 MB
)

func (s *Server) photoPath() string { return filepath.Join(s.cfg.Root, "foto.jpg") }

// photoURL es la dirección de la foto con su fecha, para que el navegador no muestre la vieja.
// Vacío si no hay foto.
func (s *Server) photoURL() string {
	fi, err := os.Stat(s.photoPath())
	if err != nil {
		return ""
	}
	return "/cuenta/foto?v=" + strconv.FormatInt(fi.ModTime().UnixNano(), 36)
}

func (s *Server) photoGet(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(s.photoPath())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=31536000")
	_, _ = w.Write(b)
}

func (s *Server) photoSave(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("quitar") == "1" {
		_ = os.Remove(s.photoPath())
		s.setFlash("ok", "Quitamos tu foto.")
		back(w, r, "/cuenta")
		return
	}
	f, _, err := r.FormFile("foto")
	if err != nil {
		s.setFlash("error", "Elige una foto (JPG o PNG) de hasta 8 MB.")
		back(w, r, "/cuenta")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, photoMaxBytes+1))
	if err != nil || len(data) > photoMaxBytes {
		s.setFlash("error", "Elige una foto (JPG o PNG) de hasta 8 MB.")
		back(w, r, "/cuenta")
		return
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		s.setFlash("error", "Esa foto no se pudo leer. Prueba con una JPG o PNG.")
		back(w, r, "/cuenta")
		return
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, orient(squareThumb(img, photoSize), jpegOrientation(data)), &jpeg.Options{Quality: 88}); err != nil {
		s.setFlash("error", "No se pudo guardar la foto: "+friendly(err))
		back(w, r, "/cuenta")
		return
	}
	if err := writeFileAtomic(s.photoPath(), buf.Bytes()); err != nil {
		s.setFlash("error", "No se pudo guardar la foto: "+friendly(err))
		back(w, r, "/cuenta")
		return
	}
	s.setFlash("ok", "Lista tu foto.")
	back(w, r, "/cuenta")
}

// squareThumb recorta el centro en cuadrado y lo reduce a size×size promediando los píxeles
// de cada celda (se ve suave, sin serrucho).
func squareThumb(src image.Image, size int) image.Image {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0 := b.Min.X + (b.Dx()-side)/2
	y0 := b.Min.Y + (b.Dy()-side)/2
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	if side <= 0 {
		return out
	}
	// Las partes transparentes de un PNG quedan color papel, no negras.
	flat := image.NewRGBA(b)
	draw.Draw(flat, b, &image.Uniform{color.RGBA{0xf4, 0xf1, 0xea, 0xff}}, image.Point{}, draw.Src)
	draw.Draw(flat, b, src, b.Min, draw.Over)
	src = flat
	for y := 0; y < size; y++ {
		sy0, sy1 := y0+y*side/size, y0+(y+1)*side/size
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < size; x++ {
			sx0, sx1 := x0+x*side/size, x0+(x+1)*side/size
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var r, g, bl, a, n uint64
			for yy := sy0; yy < sy1; yy++ {
				for xx := sx0; xx < sx1; xx++ {
					cr, cg, cb, ca := src.At(xx, yy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			out.Set(x, y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(bl / n), uint16(a / n)})
		}
	}
	return out
}

// jpegOrientation lee la etiqueta de orientación EXIF (1..8) que ponen los celulares.
// Devuelve 1 (derecha) si no hay o no se entiende.
func jpegOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			return 1
		}
		m := b[i+1]
		if m == 0xDA || m == 0xD9 {
			return 1
		}
		n := int(b[i+2])<<8 | int(b[i+3])
		if n < 2 || i+2+n > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+n]
		if m == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + n
	}
	return 1
}

func tiffOrientation(t []byte) int {
	var u16 func([]byte) int
	var u32 func([]byte) int
	switch string(t[:2]) {
	case "II":
		u16 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 }
		u32 = func(b []byte) int { return u16(b) | u16(b[2:])<<16 }
	case "MM":
		u16 = func(b []byte) int { return int(b[0])<<8 | int(b[1]) }
		u32 = func(b []byte) int { return u16(b)<<16 | u16(b[2:]) }
	default:
		return 1
	}
	off := u32(t[4:])
	if off < 8 || off+2 > len(t) {
		return 1
	}
	count := u16(t[off:])
	for k := 0; k < count; k++ {
		e := off + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if u16(t[e:]) == 0x0112 {
			if v := u16(t[e+8:]); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orient endereza una imagen cuadrada según la orientación EXIF.
func orient(src image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return src
	}
	b := src.Bounds()
	n := b.Dx()
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = n-1-x, y
			case 3:
				sx, sy = n-1-x, n-1-y
			case 4:
				sx, sy = x, n-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, n-1-x
			case 7:
				sx, sy = n-1-y, n-1-x
			case 8:
				sx, sy = n-1-y, x
			}
			dst.Set(x, y, src.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return dst
}
