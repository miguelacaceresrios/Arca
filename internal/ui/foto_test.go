package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestProfilePhoto(t *testing.T) {
	e := newEnv(t, "")
	if _, body := e.get("/"); strings.Contains(body, `<img src="/cuenta/foto`) {
		t.Fatal("sin foto no debe mostrar imagen")
	}
	// Una foto apaisada de 400×200 con un lado transparente.
	src := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	for x := 0; x < 400; x++ {
		for y := 0; y < 200; y++ {
			if x < 300 {
				src.Set(x, y, color.NRGBA{40, 90, 60, 255})
			}
		}
	}
	var pic bytes.Buffer
	_ = png.Encode(&pic, src)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("t", e.srv.token)
	fw, _ := mw.CreateFormFile("foto", "yo.png")
	_, _ = fw.Write(pic.Bytes())
	_ = mw.Close()
	resp, err := e.client().Post(e.ts.URL+"/cuenta/foto", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 303 {
		t.Fatalf("subir foto → %d", resp.StatusCode)
	}
	saved, err := os.ReadFile(e.srv.photoPath())
	if err != nil {
		t.Fatal("no guardó la foto")
	}
	img, err := jpeg.Decode(bytes.NewReader(saved))
	if err != nil || img.Bounds().Dx() != photoSize || img.Bounds().Dy() != photoSize {
		t.Fatalf("la foto debe quedar cuadrada de %d: %v %v", photoSize, img.Bounds(), err)
	}
	if r, g, b, _ := img.At(photoSize/2, photoSize/2).RGBA(); r>>8 > 80 || g>>8 < 60 || b>>8 > 100 {
		t.Fatalf("el centro debe ser el verde de la foto: %d %d %d", r>>8, g>>8, b>>8)
	}
	_, page := e.get("/")
	must(t, page, `<img src="/cuenta/foto?v=`)
	if code, _ := e.get("/cuenta/foto"); code != 200 {
		t.Fatalf("servir foto → %d", code)
	}
	must(t, e.post("/cuenta/foto", url.Values{"quitar": {"1"}}), "Quitamos tu foto")
	if _, err := os.Stat(e.srv.photoPath()); err == nil {
		t.Fatal("no quitó la foto")
	}
}
