package tools

import (
	"bytes"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func TestRealHEIC(t *testing.T) {
	fixture := os.Getenv("DRIVE_HEIC_FIXTURE")
	if fixture == "" {
		t.Skip("requires reference HEIC")
	}
	ex, err := os.ReadFile(filepath.Join(filepath.Dir(fixture), "test_exif.heic"))
	if err != nil {
		t.Fatal(err)
	}
	x, _ := orientation(ex)
	if x.Orientation != 6 || x.ISO != 800 {
		t.Fatal(x)
	}
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := Inspect(raw)
	if err != nil || m.Width <= 0 || m.Height <= 0 {
		t.Fatal(m, err)
	}
	thumb, err := Thumbnail(raw, 128)
	if err != nil {
		t.Fatal(err)
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(thumb))
	if err != nil || max(c.Width, c.Height) > 128 {
		t.Fatal(c, err)
	}
}
