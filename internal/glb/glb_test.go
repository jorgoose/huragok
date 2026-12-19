package glb

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// noisePNG returns a w×h PNG with varied pixels (so it doesn't compress to nothing), alpha 255 unless alpha is set.
func noisePNG(t *testing.T, w, h int, alpha bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			a := uint8(255)
			if alpha && x == 0 {
				a = 10
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 37), uint8(y * 91), uint8(x*y + 13), a})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testGLB builds a GLB with one indexed triangle and two embedded PNGs: an opaque one and one with alpha.
// The bufferViews are: 0 positions, 1 indices, 2 opaque PNG, 3 alpha PNG.
func testGLB(t *testing.T, opaqueSide, alphaSide int) []byte {
	t.Helper()
	var bin []byte
	var views []any
	add := func(data []byte) {
		bin = append(bin, make([]byte, pad4(len(bin)))...)
		views = append(views, map[string]any{"buffer": 0, "byteOffset": len(bin), "byteLength": len(data)})
		bin = append(bin, data...)
	}
	var pos []byte
	for _, v := range []float32{0, 0, 0, 1, 0, 0, 0, 1, 0} {
		pos = binary.LittleEndian.AppendUint32(pos, math.Float32bits(v))
	}
	add(pos)
	add([]byte{0, 0, 1, 0, 2, 0})
	add(noisePNG(t, opaqueSide, opaqueSide, false))
	add(noisePNG(t, alphaSide, alphaSide, true))

	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0"},
		"scene":  0,
		"scenes": []any{map[string]any{"nodes": []any{0}}},
		"nodes":  []any{map[string]any{"mesh": 0}},
		"meshes": []any{map[string]any{"primitives": []any{map[string]any{
			"attributes": map[string]any{"POSITION": 0}, "indices": 1, "material": 0,
		}}}},
		"accessors": []any{
			map[string]any{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3", "min": []any{0, 0, 0}, "max": []any{1, 1, 0}},
			map[string]any{"bufferView": 1, "componentType": 5123, "count": 3, "type": "SCALAR"},
		},
		"materials":   []any{map[string]any{"pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": 0}}}},
		"textures":    []any{map[string]any{"source": 0}, map[string]any{"source": 1}},
		"images":      []any{map[string]any{"bufferView": 2, "mimeType": "image/png"}, map[string]any{"bufferView": 3, "mimeType": "image/png"}},
		"bufferViews": views,
		"buffers":     []any{map[string]any{"byteLength": len(bin)}},
	}
	js, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var tmp File
	if err := json.Unmarshal(js, &tmp.JSON); err != nil {
		t.Fatal(err)
	}
	tmp.Bin = bin
	data, err := tmp.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func imageAt(t *testing.T, f *File, i int) (image.Config, string) {
	t.Helper()
	img := obj(list(f.JSON["images"])[i])
	vi, _ := num(img["bufferView"])
	data, err := f.viewBytes(obj(list(f.JSON["bufferViews"])[vi]))
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if want := "image/" + format; img["mimeType"] != want {
		t.Errorf("image %d mimeType %v but data is %s", i, img["mimeType"], want)
	}
	return cfg, format
}

func TestParseEncodeRoundTrip(t *testing.T) {
	data := testGLB(t, 8, 8)
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Triangles(); got != 1 {
		t.Errorf("Triangles = %d, want 1", got)
	}
	again, err := f.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, data) {
		t.Error("Encode(Parse(data)) differs from data")
	}
}

func TestShrinkTextures(t *testing.T) {
	f, err := Parse(testGLB(t, 64, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ShrinkTextures(16); err != nil {
		t.Fatal(err)
	}
	out, err := f.Encode()
	if err != nil {
		t.Fatal(err)
	}
	g, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Triangles(); got != 1 {
		t.Errorf("Triangles = %d after shrinking, want 1", got)
	}
	if cfg, format := imageAt(t, g, 0); format != "jpeg" || cfg.Width != 16 || cfg.Height != 16 {
		t.Errorf("opaque image = %s %dx%d, want jpeg 16x16", format, cfg.Width, cfg.Height)
	}
	if cfg, format := imageAt(t, g, 1); format != "png" || cfg.Width != 16 || cfg.Height != 16 {
		t.Errorf("alpha image = %s %dx%d, want png 16x16", format, cfg.Width, cfg.Height)
	}
	for i, v := range list(g.JSON["bufferViews"]) {
		if off, _ := num(obj(v)["byteOffset"]); off%4 != 0 {
			t.Errorf("bufferView %d offset %d not 4-byte aligned", i, off)
		}
	}
	// Geometry bytes survive the rebuild.
	idx, err := g.viewBytes(obj(list(g.JSON["bufferViews"])[1]))
	if err != nil || !bytes.Equal(idx, []byte{0, 0, 1, 0, 2, 0}) {
		t.Errorf("index bytes = %v, %v", idx, err)
	}
}

func TestShrinkTexturesNeverEnlarges(t *testing.T) {
	f, err := Parse(testGLB(t, 20, 20))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ShrinkTextures(4096); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if cfg, _ := imageAt(t, f, i); cfg.Width != 20 || cfg.Height != 20 {
			t.Errorf("image %d is %dx%d, want 20x20", i, cfg.Width, cfg.Height)
		}
	}
}

func TestParseRejectsNonGLB(t *testing.T) {
	for _, data := range [][]byte{
		[]byte("glTF\x02\x00\x00\x00junkjunkjunk"),
		[]byte("<!doctype html><html>error</html>"),
		nil,
	} {
		if _, err := Parse(data); err == nil {
			t.Errorf("Parse(%.20q) succeeded", data)
		}
	}
}
