package provider

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

// testPNG returns a blank w×h PNG.
func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testImage returns a loaded blank w×h PNG.
func testImage(t *testing.T, w, h int) *Image {
	t.Helper()
	img, err := LoadImage(testPNG(t, w, h))
	if err != nil {
		t.Fatal(err)
	}
	return &img
}

func TestLoadImage(t *testing.T) {
	img, err := LoadImage(testPNG(t, 20, 10))
	if err != nil {
		t.Fatal(err)
	}
	if img.MIME != "image/png" || img.Width != 20 || img.Height != 10 || img.Ext() != ".png" {
		t.Errorf("png: got %s %dx%d %s", img.MIME, img.Width, img.Height, img.Ext())
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 7, 9)), nil); err != nil {
		t.Fatal(err)
	}
	img, err = LoadImage(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if img.MIME != "image/jpeg" || img.Width != 7 || img.Height != 9 || img.Ext() != ".jpg" {
		t.Errorf("jpeg: got %s %dx%d %s", img.MIME, img.Width, img.Height, img.Ext())
	}

	for _, data := range [][]byte{[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), []byte("hello")} {
		if _, err := LoadImage(data); err == nil || !strings.Contains(err.Error(), "PNG or JPEG") {
			t.Errorf("LoadImage(%q) = %v, want PNG or JPEG error", data, err)
		}
	}
}
