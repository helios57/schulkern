package comm_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/comm"
)

// What a camera wrote into a picture never reaches the store, whoever uploads it and by whatever way (REQ-CUST-COMM-013, -014).

const place = "Fundort 46.8065 N 7.1620 E"

// drawn is a small picture with something on it.
func drawn() image.Image {
	m := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := range 48 {
		for x := range 64 {
			m.Set(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 5), B: uint8(x ^ y), A: 255})
		}
	}
	return m
}

// anyPNG is a small picture that no other test has.
func anyPNG() string {
	m := image.NewGray(image.Rect(0, 0, 6, 6))
	copy(m.Pix, key())
	var out bytes.Buffer
	_ = png.Encode(&out, m) // a buffer never fails
	return out.String()
}

// notes are those of a camera, with the way the picture has to be turned as the second entry, in either byte order.
func notes(order binary.AppendByteOrder, turned uint16) []byte {
	b := []byte("MM")
	if order == binary.AppendByteOrder(binary.LittleEndian) {
		b = []byte("II")
	}
	b = order.AppendUint16(b, 42)
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, 2)
	for _, e := range [][2]uint16{{0x010F, 7}, {0x0112, turned}} {
		b = order.AppendUint16(b, e[0])
		b = order.AppendUint16(b, 3)
		b = order.AppendUint32(b, 1)
		b = order.AppendUint16(b, e[1])
		b = order.AppendUint16(b, 0)
	}
	return append(order.AppendUint32(b, 0), place...)
}

func segment(marker byte, body []byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(body)+2)), body...)
}

// photographed is a JPEG as a camera writes it: with notes of every kind, and a second picture behind the first.
func photographed(t *testing.T, exif []byte) []byte {
	t.Helper()
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, drawn(), nil); err != nil {
		t.Fatal(err)
	}
	p := plain.Bytes()
	out := slices.Concat(p[:2], segment(0xE0, append([]byte("JFIF\x00\x01\x02\x01\x00\x48\x00\x48\x03\x03"), (place + "!")[:27]...)), segment(0xE1, append([]byte("Exif\x00\x00"), exif...)), segment(0xE1, []byte("http://ns.adobe.com/xap/1.0/\x00<x>"+place+"</x>")),
		segment(0xED, []byte("Photoshop 3.0\x00"+place)), segment(0xE2, []byte("MPF\x00"+place)), segment(0xE2, []byte("ICC_PROFILE\x00\x01\x01Farben")), segment(0xFE, []byte(place)), p[2:])
	return append(out, append([]byte{0xFF, 0xD8}, place...)...)
}

func chunk(kind string, body []byte) []byte {
	named := append([]byte(kind), body...)
	return binary.BigEndian.AppendUint32(append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), named...), crc32.ChecksumIEEE(named))
}

func paintedPNG(t *testing.T, exif []byte) []byte {
	t.Helper()
	var plain bytes.Buffer
	if err := png.Encode(&plain, drawn()); err != nil {
		t.Fatal(err)
	}
	p := plain.Bytes()
	const head = 8 + 25 // the signature and IHDR
	return slices.Concat(p[:head], chunk("tEXt", []byte("Comment\x00"+place)), chunk("iTXt", []byte("XML:com.adobe.xmp\x00"+place)), chunk("eXIf", exif), chunk("gAMA", []byte{0, 0, 0xB1, 0x8F}), p[head:], []byte(place))
}

func TestPictures_loseWhatTheCameraWrote(t *testing.T) {
	s := newSite(t)
	do := func(method, target string, body []byte) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest(method, target, bytes.NewReader(body)))
		return w
	}
	same := func(a, b image.Image) bool {
		for y := range 48 {
			for x := range 64 {
				if a.At(x, y) != b.At(x, y) {
					return false
				}
			}
		}
		return a.Bounds() == b.Bounds()
	}
	for _, c := range []struct {
		what, path, who, name string
		file                  []byte
		turned                string
	}{
		{"a photo of a letter, turned", comm.FilesPath, lukas, "wald.jpg", photographed(t, notes(binary.BigEndian, 6)), "\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06"},
		{"a photo of a message, in the other byte order", comm.MessageFilesPath, mirjam, "wald.jpeg", photographed(t, notes(binary.LittleEndian, 8)), "\x01\x12\x00\x03\x00\x00\x00\x01\x00\x08"},
		{"an upright photo", comm.MessageFilesPath, mirjam, "wald.jpg", photographed(t, notes(binary.BigEndian, 1)), ""},
		{"notes that are broken", comm.MessageFilesPath, mirjam, "wald.jpg", photographed(t, []byte("MM\x00\x2a\xff\xff\xff\xff"+place)), ""},
		{"a PNG", comm.MessageFilesPath, mirjam, "wald.png", paintedPNG(t, notes(binary.BigEndian, 3)), "\x01\x12\x00\x03\x00\x00\x00\x01\x00\x03"},
	} {
		s.person = s.principal(c.who)
		w := do(http.MethodPost, c.path+"?name="+c.name, c.file)
		var stored struct {
			ID   string
			Size int
		}
		if json.Unmarshal(w.Body.Bytes(), &stored) != nil || w.Code != http.StatusCreated {
			t.Errorf("%s: %d %s", c.what, w.Code, w.Body)
			continue
		}
		got := do(http.MethodGet, c.path+"/"+stored.ID, nil).Body.Bytes()
		if len(got) != stored.Size {
			t.Errorf("%s: %d bytes, told %d", c.what, len(got), stored.Size)
		}
		if strings.Contains(string(got), "46.8065") {
			t.Errorf("%s still says where it was taken", c.what)
		}
		if has := strings.Contains(string(got), "\x01\x12\x00\x03"); has != (c.turned != "") || !strings.Contains(string(got), c.turned) {
			t.Errorf("%s: the way it is turned: %v", c.what, has)
		}
		before, _, err1 := image.Decode(bytes.NewReader(c.file))
		after, _, err2 := image.Decode(bytes.NewReader(got))
		if err1 != nil || err2 != nil || !same(before, after) {
			t.Errorf("%s is another picture: %v %v", c.what, err1, err2)
		}
		if strings.HasSuffix(c.name, "g") && !strings.HasSuffix(c.name, "png") && !strings.Contains(string(got), "Farben") {
			t.Errorf("%s lost its colour profile", c.what)
		}
		if strings.HasPrefix(string(got), "\xff\xd8") && !strings.HasPrefix(string(got), "\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x02\x01\x00\x48\x00\x48\x00\x00\xff") {
			t.Errorf("%s keeps its resolution, without the small copy: %q", c.what, got[:24])
		}
	}
	// A picture that ends in the middle, or is none behind its first bytes, is refused.
	whole := photographed(t, notes(binary.BigEndian, 6))
	painted := paintedPNG(t, notes(binary.BigEndian, 3))
	s.person = s.principal(mirjam)
	for what, x := range map[string]struct {
		name string
		file []byte
	}{
		"a JPEG cut in its notes": {"a.jpg", whole[:40]}, "a JPEG cut in its picture": {"a.jpg", whole[:len(whole)-len(place)-60]}, "a JPEG without a marker": {"a.jpg", append([]byte("\xff\xd8\xff\xe0\x00\x04ab"), "xx"...)},
		"a JPEG with a short segment": {"a.jpg", []byte("\xff\xd8\xff\xe0\x00\x01")}, "a JPEG with a marker that is none": {"a.jpg", []byte("\xff\xd8\xff\x01\x00\x04ab")},
		"a PNG cut in its picture": {"a.png", painted[:len(painted)-len(place)-30]}, "a PNG cut in its notes": {"a.png", painted[:60]}, "a PNG alone": {"a.png", painted[:8]},
		"a PNG with something in its end": {"a.png", append(painted[:len(painted)-len(place)-12:len(painted)-len(place)-12], chunk("IEND", []byte(place))...)},
	} {
		if w := do(http.MethodPost, comm.MessageFilesPath+"?name="+x.name, x.file); w.Code != http.StatusUnsupportedMediaType {
			t.Errorf("%s: %d %s", what, w.Code, w.Body)
		}
	}
	if n := s.count(`message_attachments`); n != 4 {
		t.Errorf("%d files stored", n)
	}
}
