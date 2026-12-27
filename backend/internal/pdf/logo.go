package pdf

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
)

// markSide is the side of the square before the title: the school's initials on the theme colour, or its logo.
const markSide = 30.0

// drawLogo places the logo (/L1 of the page's resources) into the square with its top left corner at (x, top), as large as
// it fits and centred.
func drawLogo(page *bytes.Buffer, logo image.Image, x, top float64) {
	b := logo.Bounds()
	w, h := markSide, markSide
	if b.Dx() > b.Dy() {
		h = markSide * float64(b.Dy()) / float64(b.Dx())
	} else {
		w = markSide * float64(b.Dx()) / float64(b.Dy())
	}
	fmt.Fprintf(page, "q %s 0 0 %s %s %s cm /L1 Do Q\n", num(w), num(h), num(x+(markSide-w)/2), num(top-markSide+(markSide-h)/2))
}

// The logo in a document. The mark is 30 points wide, so 256 pixels print at 600 dpi. A document is answered in one message of
// at most 240 KB, so the logo takes at most maxLogoPDF of it, however detailed it is.
const (
	logoSide   = 256
	maxLogoPDF = 64 << 10
)

// MaxSmallLogo is the size of SmallLogo's file in bytes at most.
const MaxSmallLogo = maxLogoPDF

// SmallLogo is the logo as a PNG for a place where it is shown small and travels with every copy, such as an email: no more pixels and
// bytes than in a document.
func SmallLogo(logo image.Image) []byte {
	for side := logoSide; ; side = side * 3 / 4 {
		var file bytes.Buffer
		_ = png.Encode(&file, shrink(logo, side)) // a bytes.Buffer never fails, and the picture has at least one pixel
		if file.Len() <= MaxSmallLogo {
			return file.Bytes()
		}
	}
}

// PackLogo is a logo that goes into many documents: what each of them holds of it is made once. nil stays nil.
func PackLogo(logo image.Image) image.Image {
	if logo == nil {
		return nil
	}
	return &packedLogo{Image: logo}
}

type packedLogo struct {
	image.Image
	once          sync.Once
	picture, mask string
}

// ofMask is how a picture names its transparency.
func ofMask(object int) string { return fmt.Sprintf(" /SMask %d 0 R", object) }

// logoObjects are the two objects of the logo: the picture in RGB, which names the object of its transparency as its soft
// mask, and that mask. The logo gets smaller until both fit into maxLogoPDF.
func logoObjects(logo image.Image, maskObject int) (picture, mask string) {
	if p, ok := logo.(*packedLogo); ok {
		p.once.Do(func() { p.picture, p.mask = logoObjects(p.Image, 0) })
		return strings.Replace(p.picture, ofMask(0), ofMask(maskObject), 1), p.mask
	}
	for side := logoSide; ; side = side * 3 / 4 {
		small := shrink(logo, side)
		b := small.Bounds()
		rgb, alpha := image.NewNRGBA(b), image.NewGray(b)
		for i := 0; i < len(small.Pix); i += 4 {
			copy(rgb.Pix[i:], small.Pix[i:i+3])
			rgb.Pix[i+3] = 255
			alpha.Pix[i/4] = small.Pix[i+3]
		}
		picture = xImage("DeviceRGB", 3, ofMask(maskObject), rgb)
		mask = xImage("DeviceGray", 1, "", alpha)
		if len(picture)+len(mask) <= maxLogoPDF {
			return picture, mask
		}
	}
}

// xImage is an opaque picture as an image object. The predictors of a PDF read the same lines as a PNG holds (ISO 32000-1,
// 7.4.4.4), so the PNG encoder chooses the filter of every line.
func xImage(space string, colours int, extra string, img image.Image) string {
	var file bytes.Buffer
	_ = png.Encode(&file, img) // a bytes.Buffer never fails, and the picture has at least one pixel
	data, b := pngData(file.Bytes()), img.Bounds()
	return fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent 8 /Filter /FlateDecode"+
		" /DecodeParms << /Predictor 15 /Colors %d /Columns %d >>%s /Length %d >>\nstream\n%s\nendstream",
		b.Dx(), b.Dy(), space, colours, b.Dx(), extra, len(data), data)
}

// pngData joins the IDAT chunks of a PNG the encoder has just written.
func pngData(file []byte) []byte {
	var out []byte
	for rest := file[8:]; len(rest) >= 12; {
		n := int(binary.BigEndian.Uint32(rest))
		if string(rest[4:8]) == "IDAT" {
			out = append(out, rest[8:8+n]...)
		}
		rest = rest[12+n:]
	}
	return out
}

// shrink returns the picture with its longer side at most side pixels: each new pixel is the mean of the old ones it covers,
// weighted by their opacity, so a transparent edge brings in no colour. A smaller picture keeps its size.
func shrink(src image.Image, side int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if long := max(w, h); long > side {
		w, h = max(1, w*side/long), max(1, h*side/long)
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+(y+1)*b.Dy()/h
		for x := range w {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+(x+1)*b.Dx()/w
			var red, green, blue, alpha, n int
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
					a := int(c.A)
					red, green, blue, alpha, n = red+int(c.R)*a, green+int(c.G)*a, blue+int(c.B)*a, alpha+a, n+1
				}
			}
			if alpha > 0 {
				mean := func(sum, of int) uint8 { return uint8((sum + of/2) / of) }
				out.SetNRGBA(x, y, color.NRGBA{R: mean(red, alpha), G: mean(green, alpha), B: mean(blue, alpha), A: mean(alpha, n)})
			}
		}
	}
	return out
}
