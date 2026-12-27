package tools

import (
	"bytes"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/gen2brain/heic"
	"github.com/rwcarlsen/goexif/exif"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type Exif struct {
	Model       string `json:"model,omitempty"`
	Lens        string `json:"lens,omitempty"`
	ISO         int    `json:"iso,omitempty"`
	Orientation int    `json:"orientation,omitempty"`
}

func orientation(raw []byte) (out Exif, date string) {
	// Some malformed TIFFs trigger a panic inside the legacy EXIF reader.
	defer func() { _ = recover() }()
	if isHEIC(raw) {
		if v, err := heic.DecodeExif(bytes.NewReader(raw)); err == nil {
			out = Exif{Model: v.Model, ISO: v.ISOSpeed, Orientation: v.Orientation}
			stamp := v.DateTimeOriginal
			if stamp == "" {
				stamp = v.DateTime
			}
			if t, e := time.ParseInLocation("2006:01:02 15:04:05", stamp, time.Local); e == nil {
				date = t.Format(time.RFC3339)
			}
			return
		}
	}
	for _, magic := range [][]byte{[]byte("II*\x00"), []byte("MM\x00*")} {
		n := bytes.Index(raw, magic)
		if n < 0 {
			continue
		}
		x, err := exif.Decode(bytes.NewReader(raw[n:]))
		if err != nil {
			continue
		}
		number := func(k exif.FieldName) int {
			if t, e := x.Get(k); e == nil {
				v, _ := t.Int(0)
				return v
			}
			return 0
		}
		str := func(k exif.FieldName) string {
			if t, e := x.Get(k); e == nil {
				v, _ := t.StringVal()
				return strings.TrimSpace(v)
			}
			return ""
		}
		out = Exif{str(exif.Model), str(exif.LensModel), number(exif.ISOSpeedRatings), number(exif.Orientation)}
		if d, e := x.DateTime(); e == nil {
			date = d.Format(time.RFC3339)
		}
		break
	}
	return
}
func isHEIC(b []byte) bool {
	return len(b) >= 12 && string(b[4:8]) == "ftyp" && strings.Contains(" heic heix hevc hevx mif1 msf1 ", " "+string(b[8:12])+" ")
}
func Inspect(b []byte) (info Info, x Exif, err error) {
	defer func() {
		if recover() != nil {
			err = os.ErrInvalid
		}
	}()
	var c image.Config
	if isHEIC(b) {
		c, err = heic.DecodeConfig(bytes.NewReader(b))
	} else {
		c, _, err = image.DecodeConfig(bytes.NewReader(b))
	}
	x, info.Taken = orientation(b)
	info.Tracks = []Track{}
	info.Width, info.Height = c.Width, c.Height
	if !isHEIC(b) && x.Orientation >= 5 && x.Orientation <= 8 {
		info.Width, info.Height = info.Height, info.Width
	}
	return
}
func Thumbnail(b []byte, edge int) (data []byte, err error) {
	defer func() {
		if recover() != nil {
			err = os.ErrInvalid
		}
	}()
	info, x, err := Inspect(b)
	if err != nil {
		return nil, err
	}
	w, h := info.Width, info.Height
	maxPixels := 50000000
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		maxPixels = 16000000
	}
	if edge < 32 || edge > 2048 || w < 1 || h < 1 || w > maxPixels/h {
		return nil, os.ErrInvalid
	}
	var src image.Image
	if isHEIC(b) {
		src, err = heic.Decode(bytes.NewReader(b))
		x.Orientation = 1
	} else {
		src, _, err = image.Decode(bytes.NewReader(b))
	}
	if err != nil {
		return nil, err
	}
	width, height := src.Bounds().Dx(), src.Bounds().Dy()
	longest := max(width, height, edge)
	width, height = max(1, width*edge/longest), max(1, height*edge/longest)
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(img, img.Bounds(), src, src.Bounds(), draw.Src, nil)
	if x.Orientation >= 2 && x.Orientation <= 8 {
		rect := img.Bounds()
		if x.Orientation >= 5 {
			rect.Max.X, rect.Max.Y = height, width
		}
		rot := image.NewRGBA(rect)
		for j := 0; j < height; j++ {
			for i := 0; i < width; i++ {
				u, v := i, j
				switch x.Orientation {
				case 2, 3, 7, 8:
					u = width - 1 - i
				}
				switch x.Orientation {
				case 3, 4, 6, 7:
					v = height - 1 - j
				}
				if x.Orientation >= 5 {
					u, v = v, u
				}
				rot.SetRGBA(u, v, img.RGBAAt(i, j))
			}
		}
		img = rot
	}
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	if buf.Len() == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	return buf.Bytes(), nil
}
