package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // para leer fotos .png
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
	img, _, err := image.Decode(f)
	if err != nil {
		s.setFlash("error", "Esa foto no se pudo leer. Prueba con una JPG o PNG.")
		back(w, r, "/cuenta")
		return
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, squareThumb(img, photoSize), &jpeg.Options{Quality: 88}); err != nil {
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
