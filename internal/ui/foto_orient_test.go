package ui

import (
	"image"
	"image/color"
	"testing"
)

// exifJPEG arma el inicio de un JPEG con solo la etiqueta de orientación (Intel, little-endian).
func exifJPEG(o byte) []byte {
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, o, 0, 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	n := len(seg) + 2
	b := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte(n >> 8), byte(n)}
	return append(append(b, seg...), 0xFF, 0xD9)
}

func TestPhotoOrientation(t *testing.T) {
	for _, o := range []byte{1, 3, 6, 8} {
		if got := jpegOrientation(exifJPEG(o)); got != int(o) {
			t.Fatalf("orientación %d: leí %d", o, got)
		}
	}
	if jpegOrientation([]byte("no es jpeg")) != 1 {
		t.Fatal("un archivo raro debe quedar derecho")
	}
	// Un punto arriba a la izquierda; con orientación 6 (girar a la derecha) termina arriba a la derecha.
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	src.Set(0, 0, color.Black)
	if _, _, _, a := orient(src, 6).At(3, 0).RGBA(); a == 0 {
		t.Fatal("la foto del celular no quedó derecha")
	}
}
