package qr

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

// From rsc.io/qr gf256_test.go: a known Reed-Solomon vector (the example of the QR standard).
func TestECC_knownVector(t *testing.T) {
	data := []byte{0x10, 0x20, 0x0c, 0x56, 0x61, 0x80, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11}
	check := []byte{0xa5, 0x24, 0xd4, 0xc1, 0xed, 0x36, 0xc7, 0x87, 0x2c, 0x55}
	out := make([]byte, len(check))
	rs := newRSEncoder(qrField, len(check))
	rs.ECC(data, out)
	if !bytes.Equal(out, check) {
		t.Errorf("have %x want %x", out, check)
	}
	// The encoder reuses its buffer: a second, shorter message is not mixed with the first.
	rs.ECC(data[:4], out)
	short := make([]byte, len(check))
	newRSEncoder(qrField, len(check)).ECC(data[:4], short)
	if !bytes.Equal(out, short) {
		t.Errorf("reused encoder: %x, fresh: %x", out, short)
	}
}

// From rsc.io/qr gf256_test.go: the check bytes are linear in the data.
func TestECC_linear(t *testing.T) {
	rs := newRSEncoder(qrField, 2)
	ecc := func(d ...byte) []byte {
		out := make([]byte, 2)
		rs.ECC(d, out)
		return out
	}
	if c := ecc(0, 0); !bytes.Equal(c, []byte{0, 0}) {
		t.Errorf("ECC(0 0) = %x, want 0", c)
	}
	c2, c3, c4 := ecc(0, 1), ecc(0, 2), ecc(0, 3)
	if c2[0]^c3[0] != c4[0] || c2[1]^c3[1] != c4[1] {
		t.Errorf("ECC(0 1) ^ ECC(0 2) = %x %x, ECC(0 3) = %x", c2, c3, c4)
	}
}

func TestField_tablesMatchTheMultiplication(t *testing.T) {
	for p := 0; p < 256; p++ {
		for q := 0; q < 256; q++ {
			if got, want := int(qrField.Mul(byte(p), byte(q))), mul(p, q, 0x11d); got != want {
				t.Fatalf("Mul(%#x, %#x) = %#x, want %#x", p, q, got, want)
			}
		}
	}
	if qrField.Exp(0) != 1 || qrField.Exp(1) != 2 || qrField.Exp(255) != 1 || qrField.Exp(-1) != 0 || qrField.Log(0) != -1 {
		t.Fatal("Exp or Log is wrong at the edges")
	}
	for i := 0; i < 64; i++ {
		if _, lg := qrField.gen(i); lg[0] != 0 {
			t.Errorf("gen(%d): the leading coefficient is not 1: %x", i, lg)
		}
	}
}

// decode reads a code back through its plan: the bits of the data and check pixels, unmasked, in
// the order of their offsets (data blocks, then check blocks).
func decode(t *testing.T, c *Code) (p *plan, stream []byte) {
	t.Helper()
	v := version((c.Size - 17) / 4)
	p, err := newPlan(v, M, 0)
	if err != nil {
		t.Fatal(err)
	}
	stream = make([]byte, p.dataBytes+p.checkBytes)
	for y, row := range p.pixel {
		for x, pix := range row {
			if r := pix.role(); r != roleData && r != roleCheck {
				continue
			}
			if c.Black(x, y) != (pix&black != 0) {
				o := pix.offset()
				stream[o/8] |= 1 << (7 - o%8)
			}
		}
	}
	return p, stream
}

// bitReader reads big-endian bit fields.
type bitReader struct {
	b   []byte
	pos int
}

func (r *bitReader) read(n int) int {
	v := 0
	for range n {
		v = v<<1 | int(r.b[r.pos/8]>>(7-r.pos%8)&1)
		r.pos++
	}
	return v
}

func TestEncode_roundTripThroughThePlan(t *testing.T) {
	uri := "otpauth://totp/Spiel-Schule:lukas.meier%40example.ch?secret=KRSXG5BAONUW2ZLMEBZWKY3SMV2CA2LU&issuer=Spiel-Schule&algorithm=SHA1&digits=6&period=30"
	for _, text := range []string{uri, "0123456789", "SPIEL-SCHULE 2027", "x"} {
		c, err := Encode(text, M)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		p, stream := decode(t, c)

		// The check bytes are those of the data blocks.
		var b bitBuffer
		b.Append(stream[:p.dataBytes])
		b.AddCheckBytes(p.version, M)
		if !bytes.Equal(b.Bytes(), stream) {
			t.Fatalf("%q: the check bytes in the code do not match its data", text)
		}

		r := &bitReader{b: stream[:p.dataBytes]}
		mode := r.read(4)
		var got string
		switch mode {
		case 4: // bytes
			n := r.read(stringLen[p.version.sizeClass()])
			buf := make([]byte, n)
			for i := range buf {
				buf[i] = byte(r.read(8))
			}
			got = string(buf)
		case 1: // digits
			n := r.read(numLen[p.version.sizeClass()])
			var s strings.Builder
			for ; n >= 3; n -= 3 {
				s.WriteString(strconv.Itoa(1000 + r.read(10))[1:])
			}
			if n == 2 {
				s.WriteString(strconv.Itoa(100 + r.read(7))[1:])
			} else if n == 1 {
				s.WriteString(strconv.Itoa(r.read(4)))
			}
			got = s.String()
		case 2: // alphanumeric
			n := r.read(alphaLen[p.version.sizeClass()])
			var s strings.Builder
			for ; n >= 2; n -= 2 {
				w := r.read(11)
				s.WriteByte(alphabet[w/45])
				s.WriteByte(alphabet[w%45])
			}
			if n == 1 {
				s.WriteByte(alphabet[r.read(6)])
			}
			got = s.String()
		default:
			t.Fatalf("%q: unknown mode %d", text, mode)
		}
		if got != text {
			t.Errorf("decoded %q, want %q", got, text)
		}
	}
}

// The format pixels of level M with mask 0 read 101010000010010 (the table of ISO/IEC 18004),
// in both copies.
func TestEncode_formatInformation(t *testing.T) {
	c, err := Encode("otpauth://totp/x", M)
	if err != nil {
		t.Fatal(err)
	}
	siz := c.Size
	var topLeft, other uint32
	for i := range 15 {
		var x, y int
		switch {
		case i < 6:
			y, x = i, 8
		case i < 8:
			y, x = i+1, 8
		case i < 9:
			y, x = 8, 7
		default:
			y, x = 8, 14-i
		}
		if c.Black(x, y) {
			topLeft |= 1 << i
		}
		if i < 8 {
			y, x = 8, siz-1-i
		} else {
			y, x = siz-1-(14-i), 8
		}
		if c.Black(x, y) {
			other |= 1 << i
		}
	}
	if topLeft != 0b101010000010010 || other != topLeft {
		t.Fatalf("format bits %015b and %015b, want 101010000010010", topLeft, other)
	}
	// The three position squares: a black 7×7 ring with a black 3×3 centre.
	for _, corner := range [][2]int{{0, 0}, {siz - 7, 0}, {0, siz - 7}} {
		if !c.Black(corner[0], corner[1]) || !c.Black(corner[0]+3, corner[1]+3) || c.Black(corner[0]+1, corner[1]+1) {
			t.Errorf("no position square at %v", corner)
		}
	}
}

func TestEncode_refusesWhatDoesNotFit(t *testing.T) {
	if _, err := Encode(strings.Repeat("x", 3000), M); err == nil {
		t.Fatal("3000 bytes do not fit into version 40 at level M")
	}
	if _, err := newPlan(41, M, 0); err == nil {
		t.Fatal("version 41 does not exist")
	}
	p, _ := newPlan(1, M, 0)
	if _, err := p.encode(byteText(strings.Repeat("x", 20))); err == nil {
		t.Fatal("20 bytes do not fit into version 1")
	}
	for _, enc := range []encoding{numText("12a"), alphaText("abc")} {
		if _, err := p.encode(enc); err == nil {
			t.Errorf("%v takes characters it cannot encode", enc)
		}
	}
	if mask(-1).invert(0, 0) {
		t.Fatal("no mask inverts nothing")
	}
}

func TestSVG_drawsEveryBlackPixelOnceWithTheQuietZone(t *testing.T) {
	c, err := Encode("otpauth://totp/Spiel-Schule:a%40example.ch?secret=ABC", M)
	if err != nil {
		t.Fatal(err)
	}
	svg := c.SVG()
	side := strconv.Itoa(c.Size + 8)
	if !strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `+side+" "+side+`"`) || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("not a standalone SVG with the quiet zone:\n%.200s", svg)
	}
	// Paint the runs of the path and compare with the code.
	painted := map[[2]int]bool{}
	d := svg[strings.Index(svg, ` d="`)+4 : strings.LastIndex(svg, `"/>`)]
	for _, run := range strings.Split(strings.TrimSuffix(d, "z"), "z") {
		var x, y, n, back int
		var rest string
		parts := strings.SplitN(strings.TrimPrefix(run, "M"), "h", 2)
		xy := strings.Fields(parts[0])
		x, _ = strconv.Atoi(xy[0])
		y, _ = strconv.Atoi(xy[1])
		n, _ = strconv.Atoi(strings.Split(parts[1], "v")[0])
		rest = strings.Split(parts[1], "h-")[1]
		back, _ = strconv.Atoi(rest)
		if back != n {
			t.Fatalf("run %q does not close", run)
		}
		for i := range n {
			p := [2]int{x + i - 4, y - 4}
			if painted[p] {
				t.Fatalf("pixel %v painted twice", p)
			}
			painted[p] = true
		}
	}
	for y := range c.Size {
		for x := range c.Size {
			if c.Black(x, y) != painted[[2]int{x, y}] {
				t.Fatalf("pixel %d,%d: black %v, painted %v", x, y, c.Black(x, y), painted[[2]int{x, y}])
			}
		}
	}
}
