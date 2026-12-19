// Package glb reads and rewrites binary glTF 2.0 files: it counts triangles and shrinks embedded textures.
package glb

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"strconv"

	"golang.org/x/image/draw"
)

const (
	magic     = 0x46546C67 // "glTF"
	chunkJSON = 0x4E4F534A
	chunkBIN  = 0x004E4942
)

// File is a parsed binary glTF: its JSON chunk, decoded loosely, and its BIN chunk.
// Numbers in JSON are json.Number, so re-encoding keeps them exactly as written.
type File struct {
	JSON map[string]any
	Bin  []byte
}

// Parse reads a GLB: a 12-byte header, a JSON chunk, and an optional BIN chunk.
func Parse(data []byte) (*File, error) {
	if len(data) < 20 || binary.LittleEndian.Uint32(data) != magic {
		return nil, errors.New("not a GLB file")
	}
	if v := binary.LittleEndian.Uint32(data[4:]); v != 2 {
		return nil, fmt.Errorf("GLB version %d; only version 2 is supported", v)
	}
	total := int(binary.LittleEndian.Uint32(data[8:]))
	if total > len(data) {
		return nil, fmt.Errorf("GLB header says %d bytes but the file has %d", total, len(data))
	}
	data = data[:total]

	f := &File{}
	for off, i := 12, 0; off < len(data); i++ {
		if off+8 > len(data) {
			return nil, errors.New("truncated GLB chunk header")
		}
		n := int(binary.LittleEndian.Uint32(data[off:]))
		typ := binary.LittleEndian.Uint32(data[off+4:])
		off += 8
		if n < 0 || off+n > len(data) {
			return nil, errors.New("truncated GLB chunk")
		}
		chunk := data[off : off+n]
		off += n
		switch {
		case i == 0 && typ == chunkJSON:
			dec := json.NewDecoder(bytes.NewReader(chunk))
			dec.UseNumber()
			if err := dec.Decode(&f.JSON); err != nil {
				return nil, fmt.Errorf("decoding GLB JSON: %w", err)
			}
		case i == 0:
			return nil, errors.New("GLB does not start with a JSON chunk")
		case i == 1 && typ == chunkBIN:
			f.Bin = chunk
		}
	}
	return f, nil
}

// Encode serializes f as a GLB, padding the JSON chunk with spaces and the BIN chunk with zeros.
func (f *File) Encode() ([]byte, error) {
	js, err := json.Marshal(f.JSON)
	if err != nil {
		return nil, fmt.Errorf("encoding GLB JSON: %w", err)
	}
	js = append(js, bytes.Repeat([]byte(" "), pad4(len(js)))...)
	total := 12 + 8 + len(js)
	binLen := 0
	if f.Bin != nil {
		binLen = len(f.Bin) + pad4(len(f.Bin))
		total += 8 + binLen
	}

	out := make([]byte, 0, total)
	out = binary.LittleEndian.AppendUint32(out, magic)
	out = binary.LittleEndian.AppendUint32(out, 2)
	out = binary.LittleEndian.AppendUint32(out, uint32(total))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(js)))
	out = binary.LittleEndian.AppendUint32(out, chunkJSON)
	out = append(out, js...)
	if f.Bin != nil {
		out = binary.LittleEndian.AppendUint32(out, uint32(binLen))
		out = binary.LittleEndian.AppendUint32(out, chunkBIN)
		out = append(out, f.Bin...)
		out = append(out, make([]byte, pad4(len(f.Bin)))...)
	}
	return out, nil
}

func pad4(n int) int { return (4 - n%4) % 4 }

// Triangles counts the triangles drawn by the file: each mesh once per node that uses it,
// or each mesh once if no node does. Accessor counts are read from JSON, so this works for
// quantized and compressed meshes too.
func (f *File) Triangles() int {
	meshes := list(f.JSON["meshes"])
	accessors := list(f.JSON["accessors"])
	perMesh := make([]int, len(meshes))
	for i, m := range meshes {
		for _, p := range list(obj(m)["primitives"]) {
			prim := obj(p)
			mode, ok := num(prim["mode"])
			if !ok {
				mode = 4
			}
			count := -1
			if idx, ok := num(prim["indices"]); ok && idx < len(accessors) {
				count, _ = num(obj(accessors[idx])["count"])
			} else if pos, ok := num(obj(prim["attributes"])["POSITION"]); ok && pos < len(accessors) {
				count, _ = num(obj(accessors[pos])["count"])
			}
			switch {
			case count <= 0:
			case mode == 4:
				perMesh[i] += count / 3
			case mode == 5 || mode == 6:
				perMesh[i] += max(count-2, 0)
			}
		}
	}

	total, used := 0, false
	for _, n := range list(f.JSON["nodes"]) {
		if m, ok := num(obj(n)["mesh"]); ok && m < len(perMesh) {
			total += perMesh[m]
			used = true
		}
	}
	if !used {
		for _, t := range perMesh {
			total += t
		}
	}
	return total
}

// ShrinkTextures scales every embedded PNG or JPEG image so its longer side is at most maxSide
// (never enlarging) and re-encodes it: JPEG quality 90 when the image is fully opaque, PNG otherwise.
// An image that needs no scaling is only replaced when the re-encoded bytes are smaller.
// Images in other formats or behind URIs are left as they are.
func (f *File) ShrinkTextures(maxSide int) error {
	if slices.ContainsFunc(list(f.JSON["extensionsUsed"]), func(v any) bool { return v == "EXT_meshopt_compression" }) {
		return errors.New("shrinking textures in meshopt-compressed GLBs isn't supported")
	}
	views := list(f.JSON["bufferViews"])
	replaced := map[int][]byte{}
	for _, im := range list(f.JSON["images"]) {
		img := obj(im)
		vi, ok := num(img["bufferView"])
		if !ok || vi >= len(views) {
			continue
		}
		mime, _ := img["mimeType"].(string)
		if mime != "image/png" && mime != "image/jpeg" {
			continue
		}
		if data, done := replaced[vi]; done {
			img["mimeType"] = sniffMIME(data)
			continue
		}
		src, err := f.viewBytes(obj(views[vi]))
		if err != nil {
			return err
		}
		data, newMIME, err := shrink(src, mime, maxSide)
		if err != nil {
			return fmt.Errorf("image %v: %w", img["name"], err)
		}
		if data != nil {
			replaced[vi] = data
			img["mimeType"] = newMIME
		}
	}
	if len(replaced) == 0 {
		return nil
	}

	// Rebuild BIN: copy every view of buffer 0 in order at 4-byte-aligned offsets, substituting new images.
	var bin []byte
	for i, v := range views {
		view := obj(v)
		if b, _ := num(view["buffer"]); b != 0 {
			continue
		}
		data, ok := replaced[i]
		if !ok {
			var err error
			if data, err = f.viewBytes(view); err != nil {
				return err
			}
		}
		bin = append(bin, make([]byte, pad4(len(bin)))...)
		view["byteOffset"] = json.Number(strconv.Itoa(len(bin)))
		view["byteLength"] = json.Number(strconv.Itoa(len(data)))
		bin = append(bin, data...)
	}
	f.Bin = bin
	if bufs := list(f.JSON["buffers"]); len(bufs) > 0 {
		obj(bufs[0])["byteLength"] = json.Number(strconv.Itoa(len(bin)))
	}
	return nil
}

func (f *File) viewBytes(view map[string]any) ([]byte, error) {
	off, _ := num(view["byteOffset"])
	n, _ := num(view["byteLength"])
	if b, _ := num(view["buffer"]); b != 0 || off < 0 || n < 0 || off+n > len(f.Bin) {
		return nil, errors.New("bufferView outside the GLB's BIN chunk")
	}
	return f.Bin[off : off+n], nil
}

// shrink returns the re-encoded image and its MIME type, or nil if src should stay.
func shrink(src []byte, mime string, maxSide int) ([]byte, string, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, "", fmt.Errorf("decoding: %w", err)
	}
	b := img.Bounds()
	scaled := false
	if w, h := b.Dx(), b.Dy(); max(w, h) > maxSide {
		if w >= h {
			h, w = max(1, h*maxSide/w), maxSide
		} else {
			w, h = max(1, w*maxSide/h), maxSide
		}
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img, scaled = dst, true
	}

	var buf bytes.Buffer
	newMIME := "image/png"
	if isOpaque(img) {
		newMIME = "image/jpeg"
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	} else {
		err = png.Encode(&buf, img)
	}
	if err != nil {
		return nil, "", fmt.Errorf("encoding: %w", err)
	}
	if !scaled && (buf.Len() >= len(src) || (mime == "image/jpeg" && newMIME == "image/jpeg")) {
		return nil, "", nil // re-encoding an unscaled image only to lose quality or grow is pointless
	}
	return buf.Bytes(), newMIME, nil
}

func isOpaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
				return false
			}
		}
	}
	return true
}

func sniffMIME(data []byte) string {
	if bytes.HasPrefix(data, []byte("\x89PNG")) {
		return "image/png"
	}
	return "image/jpeg"
}

func list(v any) []any         { l, _ := v.([]any); return l }
func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }
func num(v any) (int, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := strconv.Atoi(n.String())
		return i, err == nil
	case int:
		return n, true
	case float64:
		return int(n), true
	}
	return 0, false
}
