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

func TestProbeReport(t *testing.T) {
	const header = "  Elevated token: False\n  CPU package (EMI): n/a\n  Platform (PawnIO): n/a\nt Battery_W CpuPkg_W Platform_W WholeSystem_W\n"
	const stamp = "timestamp=2026-12-13T10:00:00+08:00; elapsed=2.000s\n"
	const sample = stamp + "2.000s  n/a (battery) n/a (EMI) n/a (PawnIO) n/a (battery)\n"
	const mixed = stamp + "  raw battery: ChargeRate_mW=12000\n" +
		"2.000s  12.00 [available=true; window=unknown; source=WMI] n/a (EMI) " +
		"24.00 [available=true; window=1.000s; source=PawnIO] ≈ 36.00 [available=true; window=1.000s; source=estimate] (input)\n"
	for _, good := range []string{sample, mixed} {
		if err := checkProbeReport(header + good); err != nil {
			t.Error(err)
		}
	}
	for _, bad := range []string{stamp + "2.000s  -", stamp + "2.000s  n/a (battery)", sample + sample, sample + "3.000s  n/a"} {
		if checkProbeReport(header+bad) == nil {
			t.Errorf("accepted incomplete or extra samples: %q", bad)
		}
	}
}
