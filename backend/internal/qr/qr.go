// Copyright 2011 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package qr encodes QR codes and draws them as SVG (AGENTS.md §4). Its first user is the set-up
// code of the second factor (the otpauth address, UJ-01.S8); the QR-bill follows.
//
// Ported from rsc.io/qr v0.2.0 (qr.go, coding/qr.go, gf256/gf256.go) by The Go Authors, under the
// BSD-3 licence in the file LICENSE of this directory, which stays with the code. Changed: the
// three packages are one; the PNG and image output is replaced by SVG (the page shows it as an
// image, and the strict CSP needs no inline style for it); the mask stays 0 as in the original.
package qr

import (
	"errors"
	"strconv"
	"strings"
)

// Level is a QR error correction level. From least to most tolerant of errors: L, M, Q, H.
type Level int

const (
	L Level = iota // 20% redundant
	M              // 38% redundant
	Q              // 55% redundant
	H              // 65% redundant
)

// Encode returns an encoding of text at the given error correction level, in the smallest
// version that holds it.
func Encode(text string, level Level) (*Code, error) {
	// Pick data encoding, smallest first.
	var enc encoding
	switch {
	case numText(text).check() == nil:
		enc = numText(text)
	case alphaText(text).check() == nil:
		enc = alphaText(text)
	default:
		enc = byteText(text)
	}

	// Pick size.
	v := version(minVersion)
	for ; enc.bits(v) > v.dataBytes(level)*8; v++ {
		if v == maxVersion {
			return nil, errors.New("qr: text too long to encode as QR")
		}
	}
	p, err := newPlan(v, level, 0)
	if err != nil {
		return nil, err
	}
	return p.encode(enc)
}

// Code is a square pixel grid.
type Code struct {
	Bitmap []byte // 1 is black, 0 is white
	Size   int    // number of pixels on a side
	Stride int    // number of bytes per row
}

// Black reports whether the pixel at (x, y) is black.
func (c *Code) Black(x, y int) bool {
	return 0 <= x && x < c.Size && 0 <= y && y < c.Size &&
		c.Bitmap[y*c.Stride+x/8]&(1<<uint(7-x&7)) != 0
}

// quietZone is the white margin around the code, in pixels: 4 as the standard asks.
const quietZone = 4

// SVG draws the code as a standalone SVG image: one unit per pixel with the quiet zone, a white
// ground and one path of black runs. It scales to any size without blurring.
func (c *Code) SVG() string {
	side := strconv.Itoa(c.Size + 2*quietZone)
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ` + side + ` ` + side +
		`" width="` + side + `" height="` + side + `" shape-rendering="crispEdges">`)
	b.WriteString(`<rect width="` + side + `" height="` + side + `" fill="#fff"/><path fill="#000" d="`)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; {
			if !c.Black(x, y) {
				x++
				continue
			}
			run := 1
			for c.Black(x+run, y) {
				run++
			}
			n := strconv.Itoa(run)
			b.WriteString("M" + strconv.Itoa(x+quietZone) + " " + strconv.Itoa(y+quietZone) + "h" + n + "v1h-" + n + "z")
			x += run
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}
