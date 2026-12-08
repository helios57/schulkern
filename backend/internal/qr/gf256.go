// Copyright 2010 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Ported from rsc.io/qr v0.2.0, gf256/gf256.go (BSD-3, see LICENSE in this directory).
// Changed: one package with the encoder; only what the QR encoder uses (the field of
// polynomial 0x11d with generator 2, multiplication and the Reed-Solomon check bytes);
// the self-checks of NewField for arbitrary polynomials are left out.

package qr

// field is GF(256) defined by a polynomial, with exp and log tables.
type field struct {
	log [256]byte // log[0] is unused
	exp [510]byte
}

// newField returns the field of poly with generator α. QR codes use 0x11d and 2.
func newField(poly, α int) *field {
	var f field
	x := 1
	for i := 0; i < 255; i++ {
		f.exp[i] = byte(x)
		f.exp[i+255] = byte(x)
		f.log[x] = byte(i)
		x = mul(x, α, poly)
	}
	f.log[0] = 255
	return &f
}

// mul returns the product x*y mod poly, a GF(256) multiplication.
func mul(x, y, poly int) int {
	z := 0
	for x > 0 {
		if x&1 != 0 {
			z ^= y
		}
		x >>= 1
		y <<= 1
		if y&0x100 != 0 {
			y ^= poly
		}
	}
	return z
}

// Exp returns the base-α exponential of e in the field. If e < 0, it returns 0.
func (f *field) Exp(e int) byte {
	if e < 0 {
		return 0
	}
	return f.exp[e%255]
}

// Log returns the base-α logarithm of x in the field. If x == 0, it returns -1.
func (f *field) Log(x byte) int {
	if x == 0 {
		return -1
	}
	return int(f.log[x])
}

// Mul returns the product of x and y in the field.
func (f *field) Mul(x, y byte) byte {
	if x == 0 || y == 0 {
		return 0
	}
	return f.exp[int(f.log[x])+int(f.log[y])]
}

// rsEncoder computes Reed-Solomon check bytes over a field.
type rsEncoder struct {
	f    *field
	c    int
	lgen []byte
	p    []byte
}

func (f *field) gen(e int) (gen, lgen []byte) {
	// p = 1
	p := make([]byte, e+1)
	p[e] = 1

	for i := 0; i < e; i++ {
		// p *= (x + Exp(i))
		// p[j] = p[j]*Exp(i) + p[j+1].
		c := f.Exp(i)
		for j := 0; j < e; j++ {
			p[j] = f.Mul(p[j], c) ^ p[j+1]
		}
		p[e] = f.Mul(p[e], c)
	}

	// lp = log p.
	lp := make([]byte, e+1)
	for i, c := range p {
		if c == 0 {
			lp[i] = 255
		} else {
			lp[i] = byte(f.Log(c))
		}
	}
	return p, lp
}

// newRSEncoder returns an encoder of c check bytes.
func newRSEncoder(f *field, c int) *rsEncoder {
	_, lgen := f.gen(c)
	return &rsEncoder{f: f, c: c, lgen: lgen}
}

// ECC writes the c check bytes of data to check.
func (rs *rsEncoder) ECC(data []byte, check []byte) {
	// The check bytes are the remainder after dividing data padded with c zeros by the
	// generator polynomial.
	var p []byte
	n := len(data) + rs.c
	if len(rs.p) >= n {
		p = rs.p
	} else {
		p = make([]byte, n)
	}
	copy(p, data)
	for i := len(data); i < len(p); i++ {
		p[i] = 0
	}

	// Divide p by gen, leaving the remainder in p[len(data):]. p[0] is the most significant term,
	// and gen[0] is always 1. lgen holds log values; 255 stands for log 0.
	f := rs.f
	lgen := rs.lgen[1:]
	for i := 0; i < len(data); i++ {
		c := p[i]
		if c == 0 {
			continue
		}
		q := p[i+1:]
		exp := f.exp[f.log[c]:]
		for j, lg := range lgen {
			if lg != 255 {
				q[j] ^= exp[lg]
			}
		}
	}
	copy(check, p[len(data):n])
	rs.p = p
}
