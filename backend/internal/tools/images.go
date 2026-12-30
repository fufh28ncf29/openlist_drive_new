package tools

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/evanoberholster/imagemeta"
	"github.com/gen2brain/heic"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type Exif struct {
	Make         string   `json:"make,omitempty"`
	Model        string   `json:"model,omitempty"`
	Lens         string   `json:"lens,omitempty"`
	ISO          int      `json:"iso,omitempty"`
	Orientation  int      `json:"orientation,omitempty"`
	FocalLength  string   `json:"focalLength,omitempty"`
	FNumber      string   `json:"fNumber,omitempty"`
	ExposureTime string   `json:"exposureTime,omitempty"`
	Latitude     *float64 `json:"latitude,omitempty"`
	Longitude    *float64 `json:"longitude,omitempty"`
}

func orientation(raw []byte) (out Exif, date string) {
	defer func() { _ = recover() }()
	// Primary modern EXIF/XMP/GPS decoder supporting JPEG, HEIC, AVIF, TIFF, DNG & RAW.
	if ex, err := imagemeta.Decode(bytes.NewReader(raw)); err == nil {
		out.Make = strings.TrimSpace(ex.CameraMake())
		if out.Make == "" {
			out.Make = strings.TrimSpace(ex.IFD0.Make)
		}
		out.Model = strings.TrimSpace(ex.IFD0.Model)
		out.Lens = strings.TrimSpace(ex.ExifIFD.LensModel)
		if ex.ExifIFD.ISOSpeedRatings > 0 {
			out.ISO = int(ex.ExifIFD.ISOSpeedRatings)
		}
		if ex.IFD0.Orientation > 0 {
			out.Orientation = int(ex.IFD0.Orientation)
		}
		if fl := float64(ex.ExifIFD.FocalLength); fl > 0 && !math.IsNaN(fl) {
			out.FocalLength = fmt.Sprintf("%.1fmm", fl)
		}
		if fn := float64(ex.ExifIFD.FNumber); fn > 0 && !math.IsNaN(fn) {
			out.FNumber = fmt.Sprintf("f/%.1f", fn)
		}
		if et := strings.TrimSpace(ex.ExifIFD.ExposureTime.String()); et != "" && et != "0" && et != "0/0" {
			out.ExposureTime = et
		}
		lat, lon := ex.GPS.Latitude(), ex.GPS.Longitude()
		if !math.IsNaN(lat) && !math.IsNaN(lon) && (lat != 0 || lon != 0) && math.Abs(lat) <= 90 && math.Abs(lon) <= 180 {
			out.Latitude = &lat
			out.Longitude = &lon
		}
		if d := ex.SelectedDate(); !d.IsZero() {
			date = d.Format(time.RFC3339)
		}
	}
	// Fallback for minimal HEIC headers where gen2brain/heic directly parses EXIF boxes.
	if isHEIC(raw) && (out.Orientation == 0 || out.ISO == 0 || out.Model == "" || date == "") {
		if v, err := heic.DecodeExif(bytes.NewReader(raw)); err == nil {
			if out.Model == "" {
				out.Model = strings.TrimSpace(v.Model)
			}
			if out.ISO == 0 {
				out.ISO = v.ISOSpeed
			}
			if out.Orientation == 0 {
				out.Orientation = v.Orientation
			}
			if date == "" {
				stamp := v.DateTimeOriginal
				if stamp == "" {
					stamp = v.DateTime
				}
				if t, e := time.ParseInLocation("2006:01:02 15:04:05", stamp, time.Local); e == nil {
					date = t.Format(time.RFC3339)
				}
			}
		}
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
