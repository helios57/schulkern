// Package pictures takes out of a picture what the camera wrote into it, for every upload of the app (REQ-CUST-COMM-013, -014, REQ-CUST-GOV-073).
package pictures

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
)

// A picture carries what the camera wrote into it: where and when it was taken, with which device. The app draws a photo again before the
// upload; whoever uploads past the page is served the same here (REQ-CUST-COMM-013, -014): the server leaves all of that out while it streams
// the picture into the store. The picture itself is not touched, and the way it has to be turned stays.

// ErrPicture means that the file is no whole picture of its type.
var ErrPicture = errors.New("pictures: not a picture")

// Clean is the stream without what a camera wrote into it; a type without such data passes as it is.
func Clean(contentType string, r io.Reader) io.Reader {
	switch contentType {
	case "image/jpeg":
		return &picture{in: bufio.NewReader(r), next: jpegStart}
	case "image/png":
		return &picture{in: bufio.NewReader(r), next: pngStart}
	}
	return r
}

// picture hands on a picture part by part.
type picture struct {
	in  *bufio.Reader
	out bytes.Buffer
	// next writes the next part to out and says what follows; nil after the last one.
	next step
	err  error
}

type step func(p *picture) (step, error)

func (p *picture) Read(b []byte) (int, error) {
	for p.out.Len() == 0 {
		if p.err != nil {
			return 0, p.err
		}
		if p.next == nil {
			return 0, io.EOF
		}
		next, err := p.next(p)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			err = ErrPicture
		}
		p.next, p.err = next, err
	}
	return p.out.Read(b)
}

// The markers of a JPEG file.
const (
	jpegSOI, jpegEOI, jpegSOS    = 0xD8, 0xD9, 0xDA
	jpegAPP0, jpegAPP1, jpegAPP2 = 0xE0, 0xE1, 0xE2
	jpegAPP14, jpegAPP15         = 0xEE, 0xEF
	jpegCOM                      = 0xFE
	// jfifHead is the length of a JFIF segment without its small copy of the picture; its last two bytes are the size of that copy.
	jfifHead = 14
)

func jpegStart(p *picture) (step, error) {
	var soi [2]byte
	if _, err := io.ReadFull(p.in, soi[:]); err != nil {
		return nil, err
	}
	if soi != [2]byte{0xFF, jpegSOI} {
		return nil, ErrPicture
	}
	p.out.Write(soi[:])
	return jpegSegment, nil
}

// jpegSegment reads one segment. The size of the picture, its colours and its tables stay; notes of any kind go.
func jpegSegment(p *picture) (step, error) {
	if b, err := p.in.ReadByte(); err != nil || b != 0xFF {
		return nil, cmp.Or(err, ErrPicture)
	}
	return jpegMarker, nil
}

// jpegMarker reads a segment whose 0xFF is read already.
func jpegMarker(p *picture) (step, error) {
	marker := byte(0xFF)
	for marker == 0xFF { // a marker may be padded
		var err error
		if marker, err = p.in.ReadByte(); err != nil {
			return nil, err
		}
	}
	switch {
	case marker == jpegEOI:
		// Some cameras put a second picture behind the first, with its own notes.
		p.out.Write([]byte{0xFF, jpegEOI})
		return nil, nil
	case marker < 0xC0 || (marker >= 0xD0 && marker <= jpegSOI):
		return nil, ErrPicture
	}
	var size [2]byte
	if _, err := io.ReadFull(p.in, size[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(size[:]))
	if n < 2 {
		return nil, ErrPicture
	}
	body := make([]byte, n-2)
	if _, err := io.ReadFull(p.in, body); err != nil {
		return nil, err
	}
	switch {
	case marker == jpegAPP1:
		if tiff, isExif := bytes.CutPrefix(body, []byte("Exif\x00\x00")); isExif {
			if turned := orientation(tiff); turned > 1 {
				p.segment(jpegAPP1, append([]byte("Exif\x00\x00"), onlyTurned(turned)...))
			}
		}
	case marker == jpegAPP0 && bytes.HasPrefix(body, []byte("JFIF\x00")) && len(body) >= jfifHead:
		// Its resolution stays; behind it stands a small copy of the picture, perhaps of one that was cut since.
		p.segment(marker, append(body[:jfifHead-2:jfifHead-2], 0, 0))
	case marker == jpegCOM, marker >= jpegAPP0 && marker <= jpegAPP15 && !aboutColours(marker, body):
	default:
		p.segment(marker, body)
	}
	if marker == jpegSOS {
		return jpegScan, nil
	}
	return jpegSegment, nil
}

func (p *picture) segment(marker byte, body []byte) {
	p.out.Write([]byte{0xFF, marker})
	_ = binary.Write(&p.out, binary.BigEndian, uint16(len(body)+2))
	p.out.Write(body)
}

// aboutColours reports whether an application segment says how the picture is to be drawn: its colour profile or how its colours are coded. Every other one is a note.
func aboutColours(marker byte, body []byte) bool {
	is := func(name string) bool { return bytes.HasPrefix(body, []byte(name)) }
	return (marker == jpegAPP2 && is("ICC_PROFILE\x00")) || (marker == jpegAPP14 && is("Adobe"))
}

// jpegScan hands on the picture's data up to the next marker.
func jpegScan(p *picture) (step, error) {
	data, err := p.in.ReadSlice(0xFF)
	if errors.Is(err, bufio.ErrBufferFull) {
		p.out.Write(data)
		return jpegScan, nil
	}
	if err != nil {
		return nil, err
	}
	p.out.Write(data[:len(data)-1])
	after, err := p.in.Peek(1)
	if err != nil {
		return nil, err
	}
	switch b := after[0]; {
	case b == 0 || (b >= 0xD0 && b <= 0xD7): // a byte of the data, or a restart
		_, _ = p.in.Discard(1)
		p.out.Write([]byte{0xFF, b})
		return jpegScan, nil
	case b == 0xFF: // padding
		return jpegScan, nil
	}
	return jpegMarker, nil
}

// orientation reads from the notes of a camera how the picture is to be turned, 1 to 8; 0 when they do not say.
func orientation(tiff []byte) uint16 {
	var order binary.ByteOrder = binary.BigEndian
	if bytes.HasPrefix(tiff, []byte("II")) {
		order = binary.LittleEndian
	}
	if len(tiff) < 8 {
		return 0
	}
	at := uint64(order.Uint32(tiff[4:]))
	if at+2 > uint64(len(tiff)) {
		return 0
	}
	n := uint64(order.Uint16(tiff[at:]))
	for i := range n {
		entry := at + 2 + 12*i
		if entry+12 > uint64(len(tiff)) {
			return 0
		}
		if order.Uint16(tiff[entry:]) == 0x0112 {
			if turned := order.Uint16(tiff[entry+8:]); turned >= 1 && turned <= 8 {
				return turned
			}
			return 0
		}
	}
	return 0
}

// onlyTurned are notes that say how the picture is to be turned, and nothing else.
func onlyTurned(turned uint16) []byte {
	return []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(turned), 0, 0, 0, 0, 0, 0}
}

const pngSignature = "\x89PNG\r\n\x1a\n"

// pngParts are the chunks a picture is drawn from. Every other one is a note.
var pngParts = map[string]bool{
	"IHDR": true, "PLTE": true, "IDAT": true, "IEND": true, "tRNS": true, "gAMA": true, "cHRM": true, "sRGB": true, "iCCP": true, "sBIT": true,
	"bKGD": true, "pHYs": true, "cICP": true, "acTL": true, "fcTL": true, "fdAT": true,
}

func pngStart(p *picture) (step, error) {
	head := make([]byte, len(pngSignature))
	if _, err := io.ReadFull(p.in, head); err != nil {
		return nil, err
	}
	if string(head) != pngSignature {
		return nil, ErrPicture
	}
	p.out.Write(head)
	return pngChunk, nil
}

// maxNotes is the longest note that is read for how the picture is to be turned.
const maxNotes = 64 << 10

func pngChunk(p *picture) (step, error) {
	var head [8]byte
	if _, err := io.ReadFull(p.in, head[:]); err != nil {
		return nil, err
	}
	size, kind := int64(binary.BigEndian.Uint32(head[:4])), string(head[4:])
	switch {
	case pngParts[kind]:
		p.out.Write(head[:])
		if kind == "IEND" {
			// The end is empty but for its checksum; what stands behind it is no part of the picture.
			if size != 0 {
				return nil, ErrPicture
			}
			_, err := io.CopyN(&p.out, p.in, 4)
			return nil, err
		}
		return pngData(size + 4), nil
	case kind == "eXIf" && size <= maxNotes:
		notes := make([]byte, size+4)
		if _, err := io.ReadFull(p.in, notes); err != nil {
			return nil, err
		}
		if turned := orientation(notes[:size]); turned > 1 {
			p.chunk("eXIf", onlyTurned(turned))
		}
		return pngChunk, nil
	}
	_, err := io.CopyN(io.Discard, p.in, size+4)
	return pngChunk, err
}

// pngData hands on the rest of a chunk, a little at a time.
func pngData(left int64) step {
	return func(p *picture) (step, error) {
		n, err := io.CopyN(&p.out, p.in, min(left, maxNotes))
		if err != nil {
			return nil, err
		}
		if n == left {
			return pngChunk, nil
		}
		return pngData(left - n), nil
	}
}

func (p *picture) chunk(kind string, body []byte) {
	_ = binary.Write(&p.out, binary.BigEndian, uint32(len(body)))
	named := append([]byte(kind), body...)
	p.out.Write(named)
	_ = binary.Write(&p.out, binary.BigEndian, crc32.ChecksumIEEE(named))
}
