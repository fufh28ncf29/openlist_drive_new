package tools

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaleAndPlan(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 180, 90))); err != nil {
		t.Fatal(err)
	}
	b, err := Thumbnail(buf.Bytes(), 72)
	if err != nil {
		t.Fatal(err)
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width != 72 || c.Height != 36 {
		t.Fatal(c, err)
	}
	if _, err = Thumbnail([]byte("invalid"), 72); err == nil {
		t.Fatal("invalid input")
	}
	if p, e := (Tune{"1073741824", 8, "1048576"}).Plan(); e != nil || p.Transfers != 1 {
		t.Fatal(p, e)
	}
}
func TestRealTools(t *testing.T) {
	if os.Getenv("DRIVE_TEST_TOOLS") != "1" {
		t.Skip("requires toolchain")
	}
	for _, tool := range List() {
		if !tool.Available {
			t.Fatal(tool)
		}
	}
	ctx := context.Background()
	dir := t.TempDir()
	file := filepath.Join(dir, "frame.png")
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 120, 60)))
	if err := os.WriteFile(file, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := Probe(ctx, file)
	if err != nil || info.Width != 120 || info.Height != 60 {
		t.Fatal(info, err)
	}
	jpg, err := Frame(ctx, file, 0, 80)
	if err != nil {
		t.Fatal(err)
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
	if err != nil || c.Width != 80 || c.Height != 40 {
		t.Fatal(c, err)
	}
	f, err := Receive(ctx, dir, strings.NewReader("abcdef"), 6)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil || string(b) != "abcdef" {
		t.Fatal(err, string(b))
	}
}
