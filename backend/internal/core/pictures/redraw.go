package pictures

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // the other type Redraw reads
	"io"

	"github.com/helios57/schulkern/backend/internal/pdf"
)

// MaxPixels is the largest picture Redraw opens: opening one takes up to eight bytes a pixel.
const MaxPixels = 12_000_000

// opening lets one picture be opened at a time, so several uploads at once stay inside the memory of a small server.
var opening = make(chan struct{}, 1)

// Drawn is a picture that was drawn anew: a JPEG with three colours that holds nothing but the picture.
type Drawn struct {
	JPEG          []byte
	Width, Height int
}

// Redraw draws a JPEG or a PNG anew, the way it has to be turned, on white, with its longer side at most side pixels: nothing a camera or a program wrote into the
// file is left. ErrPicture for any other file, a broken one, and one of more than MaxPixels.
func Redraw(file []byte, side int) (Drawn, error) {
	size, kind, err := image.DecodeConfig(bytes.NewReader(file))
	if err != nil || (kind != "jpeg" && kind != "png") || size.Width < 1 || size.Height < 1 || size.Width > MaxPixels/size.Height {
		return Drawn{}, ErrPicture
	}
	opening <- struct{}{}
	defer func() { <-opening }()
	src, _, err := image.Decode(bytes.NewReader(file))
	if err != nil {
		return Drawn{}, ErrPicture
	}
	small := pdf.Shrink(src, side)
	paper := image.NewRGBA(small.Bounds())
	draw.Draw(paper, paper.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(paper, paper.Bounds(), small, image.Point{}, draw.Over)
	paper = turn(paper, turned("image/"+kind, file))
	var out bytes.Buffer
	if err := jpeg.Encode(&out, paper, &jpeg.Options{Quality: 82}); err != nil {
		return Drawn{}, err
	}
	return Drawn{JPEG: out.Bytes(), Width: paper.Bounds().Dx(), Height: paper.Bounds().Dy()}, nil
}

// turned is how the file says it is to be turned, 1 to 8 (0 for nothing said): Clean leaves of the notes only that, in one place.
func turned(contentType string, file []byte) uint16 {
	clean, err := io.ReadAll(Clean(contentType, bytes.NewReader(file)))
	if err != nil {
		return 0
	}
	at := bytes.Index(clean, onlyTurned(1)[:18])
	if at < 0 {
		return 0
	}
	return orientation(clean[at:])
}

// turn returns the picture upright; how is the number of the EXIF orientation.
func turn(src *image.RGBA, how uint16) *image.RGBA {
	if how < 2 || how > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	size := image.Rect(0, 0, w, h)
	if how >= 5 {
		size = image.Rect(0, 0, h, w)
	}
	out := image.NewRGBA(size)
	for y := range size.Dy() {
		for x := range size.Dx() {
			sx, sy := x, y
			switch how {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			out.SetRGBA(x, y, src.RGBAAt(sx, sy))
		}
	}
	return out
}
