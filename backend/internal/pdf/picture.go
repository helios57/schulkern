package pdf

import (
	"fmt"
	"image"
	"slices"
)

// Picture is a JPEG file with three colours, such as core/pictures.Redraw makes, that a page shows: it goes into the document as it is, once however often
// the same pointer is drawn.
type Picture struct {
	JPEG []byte
	// Load reads the file when it is written into the document, which then keeps none of them; it stands in the place of JPEG.
	Load          func() ([]byte, error)
	Width, Height int
}

// Picture draws a picture; (x, y) is its bottom left corner.
func (p *Page) Picture(x *Picture, left, bottom, w, h float64) {
	n := slices.Index(p.pictures, x)
	if n < 0 {
		n, p.pictures = len(p.pictures), append(p.pictures, x)
	}
	fmt.Fprintf(p.b, "q %s 0 0 %s %s %s cm /P%d Do Q\n", num(w), num(h), num(left), num(bottom), n+1)
}

// object is the picture as an object of the document.
func (x *Picture) object() (string, error) {
	file := x.JPEG
	if x.Load != nil {
		var err error
		if file, err = x.Load(); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n%s\nendstream",
		x.Width, x.Height, len(file), file), nil
}

// Shrink returns a picture with its longer side at most side pixels.
func Shrink(src image.Image, side int) *image.NRGBA { return shrink(src, side) }
