package optimize

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jorgoose/huragok/internal/glb"
)

// fakeGltfpack puts a gltfpack script first on PATH that copies -i to -o (so it never reduces anything)
// and appends each call's arguments as a line to the returned file.
func fakeGltfpack(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	body := "#!/bin/sh\necho \"$@\" >> " + argsFile + "\nwhile [ $# -gt 0 ]; do case $1 in -i) in=$2;; -o) out=$2;; esac; shift; done\ncp \"$in\" \"$out\"\n"
	if err := os.WriteFile(filepath.Join(dir, "gltfpack"), []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

// trianglesGLB returns a GLB with n non-indexed triangles and no BIN chunk.
func trianglesGLB(t *testing.T, n int) []byte {
	t.Helper()
	var f glb.File
	doc := `{"asset":{"version":"2.0"},"meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}],` +
		`"accessors":[{"componentType":5126,"count":` + strconv.Itoa(3*n) + `,"type":"VEC3"}]}`
	if err := json.Unmarshal([]byte(doc), &f.JSON); err != nil {
		t.Fatal(err)
	}
	data, err := f.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestFile(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "m.glb")
	if err := os.WriteFile(in, trianglesGLB(t, 10), 0644); err != nil {
		t.Fatal(err)
	}
	opt := Options{MaxTexture: 64}
	got, err := File(t.Context(), in, "", opt)
	if err != nil {
		t.Fatal(err)
	}
	if got.Output != filepath.Join(dir, "m.opt.glb") || got.TrianglesBefore != 10 || got.TrianglesAfter != 10 {
		t.Fatalf("result = %+v", got)
	}
	if info, err := os.Stat(got.Output); err != nil || info.Size() != int64(got.BytesAfter) {
		t.Fatalf("output = %v, err = %v", info, err)
	}
	alias := filepath.Join(dir, "alias.glb")
	if err := os.Link(in, alias); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{in, alias} {
		if _, err := File(t.Context(), in, out, opt); err == nil || err.Error() != "the output must differ from the input; huragok never overwrites it" {
			t.Errorf("output %s: %v", out, err)
		}
	}
}

func TestRunCallsGltfpack(t *testing.T) {
	argsFile := fakeGltfpack(t)
	data := trianglesGLB(t, 2)
	out, err := Run(context.Background(), data, Options{Faces: 1})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(data) {
		t.Error("output differs from what gltfpack wrote")
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	// The fake leaves 2 triangles above the target of 1, so the normal pass is followed by an aggressive one.
	calls := strings.Split(strings.TrimSpace(string(args)), "\n")
	if len(calls) != 2 || !strings.HasSuffix(calls[0], "-si 0.5 -noq") || !strings.HasSuffix(calls[1], "-si 0.5 -noq -sa") {
		t.Errorf("gltfpack calls = %q, want a -si 0.5 -noq pass, then one with -sa", calls)
	}
}

func TestRunSkipsGltfpackWithinBudget(t *testing.T) {
	argsFile := fakeGltfpack(t)
	if _, err := Run(context.Background(), trianglesGLB(t, 2), Options{Faces: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		t.Error("gltfpack ran for a mesh already within the face budget")
	}
}

func TestValidate(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // an empty directory: no gltfpack anywhere

	for o, want := range map[Options]string{
		{Faces: -1}:      "--faces must be positive",
		{MaxTexture: -1}: "--max-texture must be positive",
		{MaxTexture: 32}: "--max-texture must be at least 64",
		{Faces: 100}:     "--faces needs gltfpack on PATH: npm install -g gltfpack, or download it from https://github.com/zeux/meshoptimizer/releases",
	} {
		if err := o.Validate(); err == nil || err.Error() != want {
			t.Errorf("Validate(%+v) = %v, want %q", o, err, want)
		}
	}
	if err := (Options{MaxTexture: 1024}).Validate(); err != nil {
		t.Errorf("--max-texture alone needs no gltfpack: %v", err)
	}
}
