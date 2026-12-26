package pictures_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"runtime"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/pictures"
)

// corner is a picture of 20 by 10 whose top left quarter is red, as a JPEG that says how it is to be turned and where it was taken.
func corner(t *testing.T, turned byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 20, 10))
	for y := range 10 {
		for x := range 20 {
			img.Set(x, y, color.White)
			if x < 10 && y < 5 {
				img.Set(x, y, color.RGBA{R: 255, A: 255})
			}
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	notes := append([]byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), turned, 0, 0, 0, 0, 0, 0)
	notes = append(notes, "ZMARK-GPS-46.80N"...)
	file := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, byte(len(notes) + 2)}, notes...)
	return append(file, out.Bytes()[2:]...)
}

func TestRedraw_uprightAndWithoutNotes(t *testing.T) {
	// Where the red quarter stands once the picture is upright: left or right, top or bottom.
	want := map[byte][2]bool{1: {true, true}, 2: {false, true}, 3: {false, false}, 4: {true, false}, 5: {true, true}, 6: {false, true}, 7: {false, false}, 8: {true, false}}
	for turned, at := range want {
		got, err := pictures.Redraw(t.Context(), corner(t, turned), 100)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(got.JPEG))
		if err != nil {
			t.Fatal(err)
		}
		w, h := 20, 10
		if turned >= 5 {
			w, h = h, w
		}
		if b := img.Bounds(); b.Dx() != w || b.Dy() != h || got.Width != w || got.Height != h {
			t.Errorf("turned %d: %v, %d by %d", turned, b, got.Width, got.Height)
		}
		for _, left := range []bool{true, false} {
			for _, top := range []bool{true, false} {
				x, y := w*4/5, h*4/5
				if left {
					x = w / 5
				}
				if top {
					y = h / 5
				}
				_, green, _, _ := img.At(x, y).RGBA()
				if red := green < 0x8000; red != (left == at[0] && top == at[1]) {
					t.Errorf("turned %d: red at left %v, top %v: %v", turned, left, top, red)
				}
			}
		}
		if bytes.Contains(got.JPEG, []byte("Exif")) || bytes.Contains(got.JPEG, []byte("ZMARK")) {
			t.Errorf("turned %d: the notes are still there", turned)
		}
	}
}

func TestRedraw_smallerOnWhiteAndNothingElse(t *testing.T) {
	var clear bytes.Buffer
	if err := png.Encode(&clear, image.NewNRGBA(image.Rect(0, 0, 300, 100))); err != nil {
		t.Fatal(err)
	}
	got, err := pictures.Redraw(t.Context(), clear.Bytes(), 60)
	if err != nil || got.Width != 60 || got.Height != 20 {
		t.Fatalf("%v: %d by %d", err, got.Width, got.Height)
	}
	img, err := jpeg.Decode(bytes.NewReader(got.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := img.At(30, 10).RGBA(); r < 0xF000 {
		t.Error("what is transparent is not white")
	}
	var moving, huge bytes.Buffer
	if err := gif.Encode(&moving, image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.White}), nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&huge, image.NewPaletted(image.Rect(0, 0, 4001, 3000), color.Palette{color.White})); err != nil {
		t.Fatal(err)
	}
	for what, file := range map[string][]byte{"a GIF": moving.Bytes(), "nothing": nil, "half a picture": clear.Bytes()[:clear.Len()/2], "more than 12 million pixels": huge.Bytes()} {
		if _, err := pictures.Redraw(t.Context(), file, 60); !errors.Is(err, pictures.ErrPicture) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func testFile(t *testing.T, name string) []byte {
	t.Helper()
	file, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

// A progressive JPEG opens, one in CMYK is refused by name. What would take the memory of the server is refused before it is opened: a progressive
// JPEG of 2000 by 2000 pixels, a few KB as a file, takes 77 MB (one that is not progressive 28 MB, which is allowed), a PNG of 3000 by 3000 with 16 bits a
// colour 72 MB.
func TestRedraw_whatWouldTakeTheMemoryIsNotOpened(t *testing.T) {
	got, err := pictures.Redraw(t.Context(), testFile(t, "progressive.jpg"), 100)
	if err != nil || got.Width != 64 || got.Height != 48 {
		t.Errorf("a progressive one: %v, %d by %d", err, got.Width, got.Height)
	}
	for _, name := range []string{"cmyk.jpg", "cmyk-progressive.jpg"} {
		if _, err := pictures.Redraw(t.Context(), testFile(t, name), 100); !errors.Is(err, pictures.ErrColours) {
			t.Errorf("%s: %v", name, err)
		}
	}
	var deep bytes.Buffer
	if err := png.Encode(&deep, image.NewNRGBA64(image.Rect(0, 0, 3000, 3000))); err != nil {
		t.Fatal(err)
	}
	for what, file := range map[string][]byte{"progressive": testFile(t, "progressive-large.jpg"), "16 bits": deep.Bytes()} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := pictures.Redraw(t.Context(), file, 800)
		runtime.ReadMemStats(&after)
		if took := after.TotalAlloc - before.TotalAlloc; !errors.Is(err, pictures.ErrPicture) || took > 4<<20 {
			t.Errorf("%s: %v, %d bytes taken", what, err, took)
		}
	}
}

// Whoever waits for another picture stops with her call.
func TestRedraw_waitsNoLongerThanTheCall(t *testing.T) {
	free := pictures.Hold()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := pictures.Redraw(ctx, testFile(t, "progressive.jpg"), 100)
		done <- err
	}()
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("a call that has ended: %v", err)
	}
	free()
	if _, err := pictures.Redraw(t.Context(), testFile(t, "progressive.jpg"), 100); err != nil {
		t.Errorf("the next one: %v", err)
	}
}
