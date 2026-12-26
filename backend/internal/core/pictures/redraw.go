package pictures

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // the other type Redraw reads
	"io"

	"github.com/helios57/schulkern/backend/internal/pdf"
)

// MaxMemory is how much memory opening a picture may take, and MaxPixels how many pixels it may have: far below the 250 MB of the server at its peak (AGENTS.md
// §4), beside everything else it does.
const (
	MaxMemory = 48 << 20
	MaxPixels = 12_000_000
)

// ErrColours means that the picture has the four colours of a printing house (CMYK), which a browser shows wrongly and a page does not print.
var ErrColours = errors.New("pictures: the colours are not those of a screen")

// opening lets one picture be opened at a time, so several uploads at once stay inside the memory of a small server.
var opening = make(chan struct{}, 1)

// Drawn is a picture that was drawn anew: a JPEG with three colours that holds nothing but the picture.
type Drawn struct {
	JPEG          []byte
	Width, Height int
}

// Redraw draws a JPEG or a PNG anew, the way it has to be turned, on white, with its longer side at most side pixels: nothing a camera or a program wrote into the
// file is left. ErrColours for a JPEG in CMYK; ErrPicture for any other file, a broken one, and one that would take more than MaxMemory to open. What it takes
// is read from the head, before anything is opened. While another picture is being opened it waits as long as ctx lasts.
func Redraw(ctx context.Context, file []byte, side int) (Drawn, error) {
	kind := ""
	switch {
	case bytes.HasPrefix(file, []byte{0xFF, jpegSOI}):
		kind = "image/jpeg"
	case bytes.HasPrefix(file, []byte(pngSignature)):
		kind = "image/png"
	default:
		return Drawn{}, ErrPicture
	}
	// The cleaned file is judged and opened, so both read the same head: every part of it stands in one shape.
	file, err := io.ReadAll(Clean(kind, bytes.NewReader(file)))
	if err != nil {
		return Drawn{}, ErrPicture
	}
	w, h, need, err := cost(kind, file)
	if err != nil {
		return Drawn{}, err
	}
	if w < 1 || h < 1 || w*h > MaxPixels || need > MaxMemory {
		return Drawn{}, ErrPicture
	}
	select {
	case opening <- struct{}{}:
	case <-ctx.Done():
		return Drawn{}, ctx.Err()
	}
	defer func() { <-opening }()
	src, _, err := image.Decode(bytes.NewReader(file))
	if err != nil {
		return Drawn{}, ErrPicture
	}
	small := pdf.Shrink(src, side)
	paper := image.NewRGBA(small.Bounds())
	draw.Draw(paper, paper.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(paper, paper.Bounds(), small, image.Point{}, draw.Over)
	paper = turn(paper, turned(file))
	var out bytes.Buffer
	if err := jpeg.Encode(&out, paper, &jpeg.Options{Quality: 82}); err != nil {
		return Drawn{}, err
	}
	return Drawn{JPEG: out.Bytes(), Width: paper.Bounds().Dx(), Height: paper.Bounds().Dy()}, nil
}

// cost reads from the head of a cleaned file how large the picture is and how many bytes opening it takes at most, whatever its colours are stored as.
func cost(kind string, file []byte) (w, h, need int64, err error) {
	if kind == "image/png" {
		const head = len(pngSignature) + 8 + 13 // the first part, IHDR
		if len(file) < head || string(file[12:16]) != "IHDR" {
			return 0, 0, 0, ErrPicture
		}
		w, h = int64(binary.BigEndian.Uint32(file[16:])), int64(binary.BigEndian.Uint32(file[20:]))
		if w > MaxPixels || h > MaxPixels {
			return 0, 0, 0, ErrPicture
		}
		need = 4 * w * h
		if file[24] == 16 { // bits of a colour
			need *= 2
		}
		if file[28] != 0 { // interlaced: a part of the picture is held beside the whole
			need *= 2
		}
		return w, h, need, nil
	}
	for at := 2; at+4 <= len(file) && file[at] == 0xFF; {
		marker, size := file[at+1], int(binary.BigEndian.Uint16(file[at+2:]))
		if marker == jpegSOS || marker == jpegEOI {
			break
		}
		if marker >= 0xC0 && marker <= 0xC2 {
			if size < 8 || at+10 > len(file) {
				break
			}
			h, w = int64(binary.BigEndian.Uint16(file[at+5:])), int64(binary.BigEndian.Uint16(file[at+7:]))
			if file[at+9] == 4 {
				return 0, 0, 0, ErrColours
			}
			// Whole blocks of up to 32 pixels, three samples a pixel, and the same picture once more in RGB; a progressive one keeps four bytes of each sample besides.
			pixels := (w + 31) / 32 * 32 * ((h + 31) / 32 * 32)
			if need = 7 * pixels; marker == 0xC2 {
				need += 12 * pixels
			}
			return w, h, need, nil
		}
		at += 2 + size
	}
	return 0, 0, 0, ErrPicture
}

// turned is how a cleaned file says it is to be turned, 1 to 8 (0 for nothing said): Clean leaves of the notes only that, in one place.
func turned(file []byte) uint16 {
	at := bytes.Index(file, onlyTurned(1)[:18])
	if at < 0 {
		return 0
	}
	return orientation(file[at:])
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
