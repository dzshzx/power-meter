package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestScreenshotOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dpi.png")
	img := image.NewRGBA(image.Rect(0, 0, 686, 1115))
	const meta = "Dpi=168; Content=392x637"
	writeImage := func() {
		t.Helper()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(metadata string, valid bool) {
		t.Helper()
		if err := os.WriteFile(path+".txt", []byte(metadata), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := checkScreenshot(path, 168); (err == nil) != valid {
			t.Errorf("metadata %q, want valid=%t, got %v", metadata, valid, err)
		}
	}
	writeImage()
	check(meta, false)
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	writeImage()
	check(meta, false)
	draw.Draw(img, img.Bounds().Inset(200), image.Black, image.Point{}, draw.Src)
	writeImage()
	check(meta, true)
	check("Dpi=168;", false)
	check("Dpi=168; Content=392x638", false)
}
