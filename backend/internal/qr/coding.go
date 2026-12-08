// Copyright 2011 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Ported from rsc.io/qr v0.2.0, coding/qr.go (BSD-3, see LICENSE in this directory).
// Changed: one package with the field and the front end; unexported names; the debugging
// String methods are left out; the error of an encoding that does not fit is returned by Encode.

package qr

import (
	"fmt"
	"strings"
)

// qrField is the field for QR error correction.
var qrField = newField(0x11d, 2)

// version is a QR version: a code of version v has 4v+17 pixels on a side (1 to 40).
type version int

const (
	minVersion = 1
	maxVersion = 40
)

func (v version) sizeClass() int {
	if v <= 9 {
		return 0
	}
	if v <= 26 {
		return 1
	}
	return 2
}

// dataBytes returns the number of data bytes a code of version v and level l holds.
func (v version) dataBytes(l Level) int {
	vt := &vtab[v]
	lev := &vt.level[l]
	return vt.bytes - lev.nblock*lev.check
}

// encoding is a QR data encoding scheme: numeric, alphanumeric or 8-bit bytes.
type encoding interface {
	check() error
	bits(v version) int
	encode(b *bitBuffer, v version)
}

type bitBuffer struct {
	b    []byte
	nbit int
}

func (b *bitBuffer) Bits() int { return b.nbit }

func (b *bitBuffer) Bytes() []byte {
	if b.nbit%8 != 0 {
		panic("fractional byte")
	}
	return b.b
}

func (b *bitBuffer) Append(p []byte) {
	if b.nbit%8 != 0 {
		panic("fractional byte")
	}
	b.b = append(b.b, p...)
	b.nbit += 8 * len(p)
}

func (b *bitBuffer) Write(v uint, nbit int) {
	for nbit > 0 {
		n := nbit
		if n > 8 {
			n = 8
		}
		if b.nbit%8 == 0 {
			b.b = append(b.b, 0)
		} else {
			m := -b.nbit & 7
			if n > m {
				n = m
			}
		}
		b.nbit += n
		sh := uint(nbit - n)
		b.b[len(b.b)-1] |= uint8(v >> sh << uint(-b.nbit&7))
		v -= v >> sh << sh
		nbit -= n
	}
}

// numText is the encoding for the decimal digits 0 through 9.
type numText string

func (s numText) check() error {
	for _, c := range s {
		if c < '0' || '9' < c {
			return fmt.Errorf("non-numeric string %#q", string(s))
		}
	}
	return nil
}

var numLen = [3]int{10, 12, 14}

func (s numText) bits(v version) int {
	return 4 + numLen[v.sizeClass()] + (10*len(s)+2)/3
}

func (s numText) encode(b *bitBuffer, v version) {
	b.Write(1, 4)
	b.Write(uint(len(s)), numLen[v.sizeClass()])
	var i int
	for i = 0; i+3 <= len(s); i += 3 {
		w := uint(s[i]-'0')*100 + uint(s[i+1]-'0')*10 + uint(s[i+2]-'0')
		b.Write(w, 10)
	}
	switch len(s) - i {
	case 1:
		w := uint(s[i] - '0')
		b.Write(w, 4)
	case 2:
		w := uint(s[i]-'0')*10 + uint(s[i+1]-'0')
		b.Write(w, 7)
	}
}

// alphaText is the encoding for 0-9A-Z$%*+-./: and space.
type alphaText string

const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"

func (s alphaText) check() error {
	for _, c := range s {
		if !strings.ContainsRune(alphabet, c) {
			return fmt.Errorf("non-alphanumeric string %#q", string(s))
		}
	}
	return nil
}

var alphaLen = [3]int{9, 11, 13}

func (s alphaText) bits(v version) int {
	return 4 + alphaLen[v.sizeClass()] + (11*len(s)+1)/2
}

func (s alphaText) encode(b *bitBuffer, v version) {
	b.Write(2, 4)
	b.Write(uint(len(s)), alphaLen[v.sizeClass()])
	var i int
	for i = 0; i+2 <= len(s); i += 2 {
		w := uint(strings.IndexRune(alphabet, rune(s[i])))*45 +
			uint(strings.IndexRune(alphabet, rune(s[i+1])))
		b.Write(w, 11)
	}
	if i < len(s) {
		w := uint(strings.IndexRune(alphabet, rune(s[i])))
		b.Write(w, 6)
	}
}

// byteText is the encoding for 8-bit data. All bytes are valid.
type byteText string

func (s byteText) check() error { return nil }

var stringLen = [3]int{8, 16, 16}

func (s byteText) bits(v version) int {
	return 4 + stringLen[v.sizeClass()] + 8*len(s)
}

func (s byteText) encode(b *bitBuffer, v version) {
	b.Write(4, 4)
	b.Write(uint(len(s)), stringLen[v.sizeClass()])
	for i := 0; i < len(s); i++ {
		b.Write(uint(s[i]), 8)
	}
}

// pixel describes a single pixel in a QR code: its role, its colour before the data, and for a
// data, check or format pixel the offset of its bit.
type pixel uint32

const (
	black pixel = 1 << iota
	invert
)

func (p pixel) offset() uint { return uint(p >> 6) }

func offsetPixel(o uint) pixel { return pixel(o << 6) }

func (r pixelRole) pixel() pixel { return pixel(r << 2) }

func (p pixel) role() pixelRole { return pixelRole(p>>2) & 15 }

// pixelRole describes the role of a QR pixel.
type pixelRole uint32

const (
	_             pixelRole = iota
	rolePosition            // position squares (large)
	roleAlignment           // alignment squares (small)
	roleTiming              // timing strip between position squares
	roleFormat              // format metadata
	roleVersion             // version pattern
	roleUnused              // unused pixel
	roleData                // data bit
	roleCheck               // error correction check bit
	roleExtra
)

// mask is applied to the code to avoid patterns that look like the position squares (0 to 7).
type mask int

// http://www.swetake.com/qr/qr5_en.html
var mfunc = []func(int, int) bool{
	func(i, j int) bool { return (i+j)%2 == 0 },
	func(i, j int) bool { return i%2 == 0 },
	func(i, j int) bool { return j%3 == 0 },
	func(i, j int) bool { return (i+j)%3 == 0 },
	func(i, j int) bool { return (i/2+j/3)%2 == 0 },
	func(i, j int) bool { return i*j%2+i*j%3 == 0 },
	func(i, j int) bool { return (i*j%2+i*j%3)%2 == 0 },
	func(i, j int) bool { return (i*j%3+(i+j)%2)%2 == 0 },
}

func (m mask) invert(y, x int) bool {
	if m < 0 {
		return false
	}
	return mfunc[m](y, x)
}

// plan describes how to construct a QR code with a specific version, level and mask.
type plan struct {
	version version
	level   Level
	mask    mask

	dataBytes  int // number of data bytes
	checkBytes int // number of error correcting (checksum) bytes
	blocks     int // number of data blocks

	pixel [][]pixel // pixel map
}

// newPlan returns the plan of a QR code with the given version, level and mask.
func newPlan(v version, l Level, m mask) (*plan, error) {
	if v < minVersion || v > maxVersion {
		return nil, fmt.Errorf("invalid QR version %d", int(v))
	}
	p := vplan(v)
	fplan(l, m, p)
	lplan(v, l, p)
	mplan(m, p)
	return p, nil
}

func (b *bitBuffer) Pad(n int) {
	if n < 0 {
		panic("qr: invalid pad size")
	}
	if n <= 4 {
		b.Write(0, n)
	} else {
		b.Write(0, 4)
		n -= 4
		n -= -b.Bits() & 7
		b.Write(0, -b.Bits()&7)
		pad := n / 8
		for i := 0; i < pad; i += 2 {
			b.Write(0xec, 8)
			if i+1 >= pad {
				break
			}
			b.Write(0x11, 8)
		}
	}
}

func (b *bitBuffer) AddCheckBytes(v version, l Level) {
	nd := v.dataBytes(l)
	if b.nbit < nd*8 {
		b.Pad(nd*8 - b.nbit)
	}
	if b.nbit != nd*8 {
		panic("qr: too much data")
	}

	dat := b.Bytes()
	vt := &vtab[v]
	lev := &vt.level[l]
	db := nd / lev.nblock
	extra := nd % lev.nblock
	chk := make([]byte, lev.check)
	rs := newRSEncoder(qrField, lev.check)
	for i := 0; i < lev.nblock; i++ {
		if i == lev.nblock-extra {
			db++
		}
		rs.ECC(dat[:db], chk)
		b.Append(chk)
		dat = dat[db:]
	}

	if len(b.Bytes()) != vt.bytes {
		panic("qr: internal error")
	}
}

// encode lays text out on the plan's pixels.
func (p *plan) encode(text ...encoding) (*Code, error) {
	var b bitBuffer
	for _, t := range text {
		if err := t.check(); err != nil {
			return nil, err
		}
		t.encode(&b, p.version)
	}
	if b.Bits() > p.dataBytes*8 {
		return nil, fmt.Errorf("cannot encode %d bits into %d-bit code", b.Bits(), p.dataBytes*8)
	}
	b.AddCheckBytes(p.version, p.level)
	bytes := b.Bytes()

	// Now we have the checksum bytes and the data bytes. Construct the actual code.
	c := &Code{Size: len(p.pixel), Stride: (len(p.pixel) + 7) &^ 7}
	c.Bitmap = make([]byte, c.Stride*c.Size)
	crow := c.Bitmap
	for _, row := range p.pixel {
		for x, pix := range row {
			switch pix.role() {
			case roleData, roleCheck:
				o := pix.offset()
				if bytes[o/8]&(1<<uint(7-o&7)) != 0 {
					pix ^= black
				}
			}
			if pix&black != 0 {
				crow[x/8] |= 1 << uint(7-x&7)
			}
		}
		crow = crow[c.Stride:]
	}
	return c, nil
}

// versionInfo is the metadata of a version.
type versionInfo struct {
	apos    int
	astride int
	bytes   int
	pattern int
	level   [4]levelInfo
}

type levelInfo struct {
	nblock int
	check  int
}

var vtab = []versionInfo{
	{},
	{100, 100, 26, 0x0, [4]levelInfo{{1, 7}, {1, 10}, {1, 13}, {1, 17}}},          // 1
	{16, 100, 44, 0x0, [4]levelInfo{{1, 10}, {1, 16}, {1, 22}, {1, 28}}},          // 2
	{20, 100, 70, 0x0, [4]levelInfo{{1, 15}, {1, 26}, {2, 18}, {2, 22}}},          // 3
	{24, 100, 100, 0x0, [4]levelInfo{{1, 20}, {2, 18}, {2, 26}, {4, 16}}},         // 4
	{28, 100, 134, 0x0, [4]levelInfo{{1, 26}, {2, 24}, {4, 18}, {4, 22}}},         // 5
	{32, 100, 172, 0x0, [4]levelInfo{{2, 18}, {4, 16}, {4, 24}, {4, 28}}},         // 6
	{20, 16, 196, 0x7c94, [4]levelInfo{{2, 20}, {4, 18}, {6, 18}, {5, 26}}},       // 7
	{22, 18, 242, 0x85bc, [4]levelInfo{{2, 24}, {4, 22}, {6, 22}, {6, 26}}},       // 8
	{24, 20, 292, 0x9a99, [4]levelInfo{{2, 30}, {5, 22}, {8, 20}, {8, 24}}},       // 9
	{26, 22, 346, 0xa4d3, [4]levelInfo{{4, 18}, {5, 26}, {8, 24}, {8, 28}}},       // 10
	{28, 24, 404, 0xbbf6, [4]levelInfo{{4, 20}, {5, 30}, {8, 28}, {11, 24}}},      // 11
	{30, 26, 466, 0xc762, [4]levelInfo{{4, 24}, {8, 22}, {10, 26}, {11, 28}}},     // 12
	{32, 28, 532, 0xd847, [4]levelInfo{{4, 26}, {9, 22}, {12, 24}, {16, 22}}},     // 13
	{24, 20, 581, 0xe60d, [4]levelInfo{{4, 30}, {9, 24}, {16, 20}, {16, 24}}},     // 14
	{24, 22, 655, 0xf928, [4]levelInfo{{6, 22}, {10, 24}, {12, 30}, {18, 24}}},    // 15
	{24, 24, 733, 0x10b78, [4]levelInfo{{6, 24}, {10, 28}, {17, 24}, {16, 30}}},   // 16
	{28, 24, 815, 0x1145d, [4]levelInfo{{6, 28}, {11, 28}, {16, 28}, {19, 28}}},   // 17
	{28, 26, 901, 0x12a17, [4]levelInfo{{6, 30}, {13, 26}, {18, 28}, {21, 28}}},   // 18
	{28, 28, 991, 0x13532, [4]levelInfo{{7, 28}, {14, 26}, {21, 26}, {25, 26}}},   // 19
	{32, 28, 1085, 0x149a6, [4]levelInfo{{8, 28}, {16, 26}, {20, 30}, {25, 28}}},  // 20
	{26, 22, 1156, 0x15683, [4]levelInfo{{8, 28}, {17, 26}, {23, 28}, {25, 30}}},  // 21
	{24, 24, 1258, 0x168c9, [4]levelInfo{{9, 28}, {17, 28}, {23, 30}, {34, 24}}},  // 22
	{28, 24, 1364, 0x177ec, [4]levelInfo{{9, 30}, {18, 28}, {25, 30}, {30, 30}}},  // 23
	{26, 26, 1474, 0x18ec4, [4]levelInfo{{10, 30}, {20, 28}, {27, 30}, {32, 30}}}, // 24
	{30, 26, 1588, 0x191e1, [4]levelInfo{{12, 26}, {21, 28}, {29, 30}, {35, 30}}}, // 25
	{28, 28, 1706, 0x1afab, [4]levelInfo{{12, 28}, {23, 28}, {34, 28}, {37, 30}}}, // 26
	{32, 28, 1828, 0x1b08e, [4]levelInfo{{12, 30}, {25, 28}, {34, 30}, {40, 30}}}, // 27
	{24, 24, 1921, 0x1cc1a, [4]levelInfo{{13, 30}, {26, 28}, {35, 30}, {42, 30}}}, // 28
	{28, 24, 2051, 0x1d33f, [4]levelInfo{{14, 30}, {28, 28}, {38, 30}, {45, 30}}}, // 29
	{24, 26, 2185, 0x1ed75, [4]levelInfo{{15, 30}, {29, 28}, {40, 30}, {48, 30}}}, // 30
	{28, 26, 2323, 0x1f250, [4]levelInfo{{16, 30}, {31, 28}, {43, 30}, {51, 30}}}, // 31
	{32, 26, 2465, 0x209d5, [4]levelInfo{{17, 30}, {33, 28}, {45, 30}, {54, 30}}}, // 32
	{28, 28, 2611, 0x216f0, [4]levelInfo{{18, 30}, {35, 28}, {48, 30}, {57, 30}}}, // 33
	{32, 28, 2761, 0x228ba, [4]levelInfo{{19, 30}, {37, 28}, {51, 30}, {60, 30}}}, // 34
	{28, 24, 2876, 0x2379f, [4]levelInfo{{19, 30}, {38, 28}, {53, 30}, {63, 30}}}, // 35
	{22, 26, 3034, 0x24b0b, [4]levelInfo{{20, 30}, {40, 28}, {56, 30}, {66, 30}}}, // 36
	{26, 26, 3196, 0x2542e, [4]levelInfo{{21, 30}, {43, 28}, {59, 30}, {70, 30}}}, // 37
	{30, 26, 3362, 0x26a64, [4]levelInfo{{22, 30}, {45, 28}, {62, 30}, {74, 30}}}, // 38
	{24, 28, 3532, 0x27541, [4]levelInfo{{24, 30}, {47, 28}, {65, 30}, {77, 30}}}, // 39
	{28, 28, 3706, 0x28c69, [4]levelInfo{{25, 30}, {49, 28}, {68, 30}, {81, 30}}}, // 40
}

func grid(siz int) [][]pixel {
	m := make([][]pixel, siz)
	pix := make([]pixel, siz*siz)
	for i := range m {
		m[i], pix = pix[:siz], pix[siz:]
	}
	return m
}

// vplan creates a plan for the given version.
func vplan(v version) *plan {
	p := &plan{version: v}
	siz := 17 + int(v)*4
	m := grid(siz)
	p.pixel = m

	// Timing markers (overwritten by boxes).
	const ti = 6 // timing is in row/column 6 (counting from 0)
	for i := range m {
		p := roleTiming.pixel()
		if i&1 == 0 {
			p |= black
		}
		m[i][ti] = p
		m[ti][i] = p
	}

	// Position boxes.
	posBox(m, 0, 0)
	posBox(m, siz-7, 0)
	posBox(m, 0, siz-7)

	// Alignment boxes.
	info := &vtab[v]
	for x := 4; x+5 < siz; {
		for y := 4; y+5 < siz; {
			// don't overwrite timing markers
			if !((x < 7 && y < 7) || (x < 7 && y+5 >= siz-7) || (x+5 >= siz-7 && y < 7)) {
				alignBox(m, x, y)
			}
			if y == 4 {
				y = info.apos
			} else {
				y += info.astride
			}
		}
		if x == 4 {
			x = info.apos
		} else {
			x += info.astride
		}
	}

	// Version pattern.
	pat := vtab[v].pattern
	if pat != 0 {
		v := pat
		for x := 0; x < 6; x++ {
			for y := 0; y < 3; y++ {
				p := roleVersion.pixel()
				if v&1 != 0 {
					p |= black
				}
				m[siz-11+y][x] = p
				m[x][siz-11+y] = p
				v >>= 1
			}
		}
	}

	// One lonely black pixel
	m[siz-8][8] = roleUnused.pixel() | black

	return p
}

// fplan adds the format pixels.
func fplan(l Level, m mask, p *plan) {
	fb := uint32(l^1) << 13 // level: L=01, M=00, Q=11, H=10
	fb |= uint32(m) << 10   // mask
	const formatPoly = 0x537
	rem := fb
	for i := 14; i >= 10; i-- {
		if rem&(1<<uint(i)) != 0 {
			rem ^= formatPoly << uint(i-10)
		}
	}
	fb |= rem
	invertBits := uint32(0x5412)
	siz := len(p.pixel)
	for i := uint(0); i < 15; i++ {
		pix := roleFormat.pixel() + offsetPixel(i)
		if (fb>>i)&1 == 1 {
			pix |= black
		}
		if (invertBits>>i)&1 == 1 {
			pix ^= invert | black
		}
		// top left
		switch {
		case i < 6:
			p.pixel[i][8] = pix
		case i < 8:
			p.pixel[i+1][8] = pix
		case i < 9:
			p.pixel[8][7] = pix
		default:
			p.pixel[8][14-i] = pix
		}
		// bottom right
		switch {
		case i < 8:
			p.pixel[8][siz-1-int(i)] = pix
		default:
			p.pixel[siz-1-int(14-i)][8] = pix
		}
	}
}

// lplan adds the error correction level to a version-only plan.
func lplan(v version, l Level, p *plan) {
	p.level = l

	nblock := vtab[v].level[l].nblock
	ne := vtab[v].level[l].check
	nde := (vtab[v].bytes - ne*nblock) / nblock
	extra := (vtab[v].bytes - ne*nblock) % nblock
	dataBits := (nde*nblock + extra) * 8
	checkBits := ne * nblock * 8

	p.dataBytes = vtab[v].bytes - ne*nblock
	p.checkBytes = ne * nblock
	p.blocks = nblock

	// Make data + checksum pixels.
	data := make([]pixel, dataBits)
	for i := range data {
		data[i] = roleData.pixel() | offsetPixel(uint(i))
	}
	check := make([]pixel, checkBits)
	for i := range check {
		check[i] = roleCheck.pixel() | offsetPixel(uint(i+dataBits))
	}

	// Split into blocks.
	dataList := make([][]pixel, nblock)
	checkList := make([][]pixel, nblock)
	for i := 0; i < nblock; i++ {
		// The last few blocks have an extra data byte (8 pixels).
		nd := nde
		if i >= nblock-extra {
			nd++
		}
		dataList[i], data = data[0:nd*8], data[nd*8:]
		checkList[i], check = check[0:ne*8], check[ne*8:]
	}

	// Build up bit sequence, taking first byte of each block, then second byte, and so on.
	// Then checksums.
	bits := make([]pixel, dataBits+checkBits)
	dst := bits
	for i := 0; i < nde+1; i++ {
		for _, b := range dataList {
			if i*8 < len(b) {
				copy(dst, b[i*8:(i+1)*8])
				dst = dst[8:]
			}
		}
	}
	for i := 0; i < ne; i++ {
		for _, b := range checkList {
			if i*8 < len(b) {
				copy(dst, b[i*8:(i+1)*8])
				dst = dst[8:]
			}
		}
	}

	// Sweep up pair of columns, then down, assigning to right then left pixel. Repeat.
	// See Figure 2 of http://www.pclviewer.com/rs2/qrtopology.htm
	siz := len(p.pixel)
	rem := make([]pixel, 7)
	for i := range rem {
		rem[i] = roleExtra.pixel()
	}
	src := append(bits, rem...)
	for x := siz; x > 0; {
		for y := siz - 1; y >= 0; y-- {
			if p.pixel[y][x-1].role() == 0 {
				p.pixel[y][x-1], src = src[0], src[1:]
			}
			if p.pixel[y][x-2].role() == 0 {
				p.pixel[y][x-2], src = src[0], src[1:]
			}
		}
		x -= 2
		if x == 7 { // vertical timing strip
			x--
		}
		for y := 0; y < siz; y++ {
			if p.pixel[y][x-1].role() == 0 {
				p.pixel[y][x-1], src = src[0], src[1:]
			}
			if p.pixel[y][x-2].role() == 0 {
				p.pixel[y][x-2], src = src[0], src[1:]
			}
		}
		x -= 2
	}
}

// mplan adds the mask to a version and level plan.
func mplan(m mask, p *plan) {
	p.mask = m
	for y, row := range p.pixel {
		for x, pix := range row {
			if r := pix.role(); (r == roleData || r == roleCheck || r == roleExtra) && p.mask.invert(y, x) {
				row[x] ^= black | invert
			}
		}
	}
}

// posBox draws a position (large) box at upper left x, y.
func posBox(m [][]pixel, x, y int) {
	pos := rolePosition.pixel()
	// box
	for dy := 0; dy < 7; dy++ {
		for dx := 0; dx < 7; dx++ {
			p := pos
			if dx == 0 || dx == 6 || dy == 0 || dy == 6 || 2 <= dx && dx <= 4 && 2 <= dy && dy <= 4 {
				p |= black
			}
			m[y+dy][x+dx] = p
		}
	}
	// white border
	for dy := -1; dy < 8; dy++ {
		if 0 <= y+dy && y+dy < len(m) {
			if x > 0 {
				m[y+dy][x-1] = pos
			}
			if x+7 < len(m) {
				m[y+dy][x+7] = pos
			}
		}
	}
	for dx := -1; dx < 8; dx++ {
		if 0 <= x+dx && x+dx < len(m) {
			if y > 0 {
				m[y-1][x+dx] = pos
			}
			if y+7 < len(m) {
				m[y+7][x+dx] = pos
			}
		}
	}
}

// alignBox draws an alignment (small) box at upper left x, y.
func alignBox(m [][]pixel, x, y int) {
	align := roleAlignment.pixel()
	for dy := 0; dy < 5; dy++ {
		for dx := 0; dx < 5; dx++ {
			p := align
			if dx == 0 || dx == 4 || dy == 0 || dy == 4 || dx == 2 && dy == 2 {
				p |= black
			}
			m[y+dy][x+dx] = p
		}
	}
}
