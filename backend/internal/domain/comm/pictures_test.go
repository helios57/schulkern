package comm_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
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

// What a camera wrote into a picture never reaches the store, by whatever way (core/pictures has the cases) (REQ-CUST-COMM-013, -014).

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

func TestPictures_loseWhatTheCameraWrote(t *testing.T) {
	s := newSite(t)
	do := func(method, target string, body []byte) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest(method, target, bytes.NewReader(body)))
		return w
	}
	for _, c := range []struct {
		what, path, who, name string
		file                  []byte
		turned                string
	}{
		{"a photo of a letter, turned", comm.FilesPath, lukas, "wald.jpg", photographed(t, notes(binary.BigEndian, 6)), "\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06"},
		{"a photo of a message, in the other byte order", comm.MessageFilesPath, mirjam, "wald.jpeg", photographed(t, notes(binary.LittleEndian, 8)), "\x01\x12\x00\x03\x00\x00\x00\x01\x00\x08"},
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
		if has := strings.Contains(string(got), "\x01\x12\x00\x03"); !has || !strings.Contains(string(got), c.turned) {
			t.Errorf("%s: the way it is turned: %v", c.what, has)
		}
	}
	s.person = s.principal(mirjam)
	if w := do(http.MethodPost, comm.MessageFilesPath+"?name=a.jpg", photographed(t, notes(binary.BigEndian, 6))[:40]); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a photo cut in its notes: %d %s", w.Code, w.Body)
	}
	if n := s.count(`message_attachments`); n != 1 {
		t.Errorf("%d files stored", n)
	}
}
