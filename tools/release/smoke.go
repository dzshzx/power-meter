package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// runSmoke 运行已构建程序的各命令行入口，确保均不会弹出窗口或请求 UAC。
func runSmoke(args []string) error {
	fs := flag.NewFlagSet("smoke", flag.ContinueOnError)
	exe := fs.String("exe", "", "PowerMeter.exe to test")
	work := fs.String("work", "", "empty directory for the outputs")
	if err := parse(fs, args, "exe", "work"); err != nil {
		return err
	}
	return smoke(*exe, *work)
}

func smoke(exe, work string) error {
	if err := emptyDir(work); err != nil {
		return err
	}
	checks := []struct {
		name  string
		check func(exe, work string) error
	}{
		{"invalid arguments exit 2", smokeInvalid},
		{"third-party notices", smokeNotices},
		{"power probe", smokeProbe},
		{"window screenshots at system DPI and 175%", smokeScreenshot},
		{"tray preview", smokeTray},
		{"self-test", smokeSelfTest},
	}
	for _, c := range checks {
		if err := c.check(exe, work); err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
		fmt.Println("PASS", c.name)
	}
	return nil
}

func smokeInvalid(exe, _ string) error {
	for _, args := range [][]string{{"--wat"}, {"--self-test"}, {"--help"}, {"--power-probe", "x", "0"}, {"--no-elevate", "extra"}} {
		code, _ := runCode(exe, args...)
		if code != 2 {
			return fmt.Errorf("%v exited %d", args, code)
		}
	}
	return nil
}

func smokeNotices(exe, work string) error {
	path := filepath.Join(work, "notices.txt")
	if err := run(exe, "--third-party-notices", path); err != nil {
		return err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for _, want := range []string{"GNU LESSER GENERAL PUBLIC LICENSE", "IntelMSR.bin", "Lucide", "github.com/egoist/mygo"} {
		if !bytes.Contains(text, []byte(want)) {
			return fmt.Errorf("notices lack %q", want)
		}
	}
	return nil
}

func smokeProbe(exe, work string) error {
	path := filepath.Join(work, "probe.txt")
	if err := run(exe, "--power-probe", path, "1"); err != nil {
		return err
	}
	report, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return checkProbeReport(string(report))
}

func checkProbeReport(report string) error {
	header, sample, ok := strings.Cut(strings.TrimSpace(report), "\ntimestamp=")
	if !ok {
		return fmt.Errorf("missing power sample")
	}
	for _, field := range []string{"Elevated token: ", "CPU package (EMI): ", "Platform (PawnIO): ", "WholeSystem_W"} {
		if !strings.Contains(header, field) {
			return fmt.Errorf("the report omits %q", field)
		}
	}
	_, row, _ := strings.Cut(sample, "\n")
	for strings.HasPrefix(row, "  raw battery: ") {
		_, row, _ = strings.Cut(row, "\n")
	}
	const unavailable = `n/a \((?:[^()\n]|\([^()\n]*\))+\)`
	const watts = `(?:≈ )?-?\d+\.\d+ \[available=true; [^\]\n]+\]`
	const column = `[ \t]+(?:` + unavailable + `|` + watts + `)`
	const powerRow = `^\d+\.\d+s(?:` + column + `){4}(?: \([^)\n]+\))?$`
	if !regexp.MustCompile(powerRow).MatchString(row) {
		return fmt.Errorf("expected one power sample with four readings, got %q", row)
	}
	return nil
}

func smokeScreenshot(exe, work string) error {
	path := filepath.Join(work, "screenshot.png")
	if err := run(exe, "--screenshot", path); err != nil {
		return err
	}
	if err := checkScreenshot(path, 0); err != nil {
		return err
	}
	path = filepath.Join(work, "dpi.png")
	if err := run(exe, "--screenshot", path, "168"); err != nil {
		return err
	}
	return checkScreenshot(path, 168)
}

func checkScreenshot(path string, requested int) error {
	meta, err := os.ReadFile(path + ".txt")
	if err != nil {
		return err
	}
	var dpi, w, h int
	_, err = fmt.Sscanf(string(meta), "Dpi=%d; Content=%dx%d", &dpi, &w, &h)
	if err != nil || dpi < 96 || (requested != 0 && dpi != requested) || w != 392 || h < w {
		return fmt.Errorf("unexpected %s metadata: %q", path, meta)
	}

	pixels := func(dip int) int { return int(math.Ceil(float64(dip) * float64(dpi) / 96)) }
	return checkImage(path, image.Pt(pixels(w), pixels(h)))
}

func smokeTray(exe, work string) error {
	path := filepath.Join(work, "tray.png")
	if err := run(exe, "--tray-preview", path, "42", "discharging"); err != nil {
		return err
	}
	return checkImage(path, image.Pt(64, 64))
}

func smokeSelfTest(exe, work string) error {
	path := filepath.Join(work, "self-test.txt")
	err := run(exe, "--self-test", path)
	report, readErr := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, report)
	}
	if readErr != nil {
		return readErr
	}
	text := string(report)
	if strings.Contains(text, "FAIL") || !strings.Contains(text, "PASS  MiSans faces are embedded and register\n") ||
		!strings.HasSuffix(text, "\n\nPower self test passed.\n") {
		return fmt.Errorf("unexpected report:\n%s", text)
	}
	return nil
}

func checkImage(path string, want image.Point) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return err
	}
	if got := img.Bounds().Size(); got != want {
		return fmt.Errorf("%s is %v, want %v", path, got, want)
	}

	var first color.Color
	for y := want.Y / 4; y < 3*want.Y/4; y++ {
		for x := want.X / 4; x < 3*want.X/4; x++ {
			pixel := img.At(x, y)
			_, _, _, a := pixel.RGBA()
			if a != 0xffff {
				continue
			}
			if first != nil && first != pixel {
				return nil
			}
			first = pixel
		}
	}
	return fmt.Errorf("%s has no visible contrast", path)
}
