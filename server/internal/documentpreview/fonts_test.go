package documentpreview

import (
	"bytes"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMacChinesePreview(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS system fonts")
	}
	for _, tool := range []string{"soffice", "pdftoppm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "proof.html"), []byte(`<meta charset="utf-8"><p style="font-family:SimSun">中文显示测试</p>`), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("soffice", "-env:UserInstallation=file://"+dir+"/profile", "--headless", "--convert-to", "pdf", "proof.html")
	cmd.Dir = dir
	env, err := converterEnv(dir)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	data, err := exec.Command("pdftoppm", "-png", "-singlefile", "-scale-to", "1000", filepath.Join(dir, "proof.pdf")).Output()
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	ink := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			r, _, _, _ := img.At(x, y).RGBA()
			if r < 0x9999 {
				ink++
			}
		}
	}
	if ink < 80 {
		t.Fatalf("Chinese glyphs missing from raster: %d dark pixels", ink)
	}
}
