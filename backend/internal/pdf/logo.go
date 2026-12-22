package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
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

// logoObjects are the two objects of the logo: the picture in RGB, which names the object of its transparency as its soft
// mask, and that mask.
func logoObjects(logo image.Image, maskObject int) (picture, mask string) {
	b := logo.Bounds()
	rgb := make([]byte, 0, 3*b.Dx()*b.Dy())
	alpha := make([]byte, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(logo.At(x, y)).(color.NRGBA)
			rgb = append(rgb, c.R, c.G, c.B)
			alpha = append(alpha, c.A)
		}
	}
	stream := func(space, extra string, data []byte) string {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		_, _ = w.Write(data) // a bytes.Buffer never fails
		_ = w.Close()
		return fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent 8 /Filter /FlateDecode%s /Length %d >>\nstream\n%s\nendstream",
			b.Dx(), b.Dy(), space, extra, z.Len(), z.String())
	}
	return stream("DeviceRGB", fmt.Sprintf(" /SMask %d 0 R", maskObject), rgb), stream("DeviceGray", "", alpha)
}
