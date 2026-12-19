// Package optimize makes GLBs game-ready: fewer triangles via gltfpack, smaller textures via package glb.
package optimize

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jorgoose/huragok/internal/glb"
)

// Options says what to reduce; 0 leaves that part as it is.
type Options struct {
	Faces      int // target triangle count
	MaxTexture int // longest texture side in pixels
}

// Enabled reports whether o changes anything.
func (o Options) Enabled() bool { return o.Faces > 0 || o.MaxTexture > 0 }

// Validate checks the values and, when Faces is set, that gltfpack is installed, so a run can fail
// before any paid generation starts.
func (o Options) Validate() error {
	switch {
	case o.Faces < 0:
		return errors.New("--faces must be positive")
	case o.MaxTexture < 0:
		return errors.New("--max-texture must be positive")
	case o.MaxTexture > 0 && o.MaxTexture < 64:
		return errors.New("--max-texture must be at least 64")
	}
	if o.Faces > 0 {
		if _, err := exec.LookPath(gltfpack); err != nil {
			return errors.New("--faces needs gltfpack on PATH: npm install -g gltfpack, or download it from https://github.com/zeux/meshoptimizer/releases")
		}
	}
	return nil
}

// gltfpack is looked up on PATH; tests put a fake there.
const gltfpack = "gltfpack"

// Run returns data reduced to at most o.Faces triangles (via gltfpack) with textures of at most
// o.MaxTexture pixels (via glb.ShrinkTextures). A mesh already within o.Faces is not simplified.
func Run(ctx context.Context, data []byte, o Options) ([]byte, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	f, err := glb.Parse(data)
	if err != nil {
		return nil, err
	}
	if tris := f.Triangles(); o.Faces > 0 && tris > o.Faces {
		if data, err = simplify(ctx, data, float64(o.Faces)/float64(tris)); err != nil {
			return nil, err
		}
	}
	if o.MaxTexture > 0 {
		if f, err = glb.Parse(data); err != nil {
			return nil, err
		}
		if err := f.ShrinkTextures(o.MaxTexture); err != nil {
			return nil, err
		}
		if data, err = f.Encode(); err != nil {
			return nil, err
		}
	}
	return data, nil
}

// simplify runs gltfpack -si ratio -noq; -noq keeps the output readable by engines without KHR_mesh_quantization.
func simplify(ctx context.Context, data []byte, ratio float64) ([]byte, error) {
	dir, err := os.MkdirTemp("", "huragok-optimize-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in.glb"), filepath.Join(dir, "out.glb")
	if err := os.WriteFile(in, data, 0600); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, gltfpack, "-i", in, "-o", out, "-si", strconv.FormatFloat(ratio, 'f', -1, 64), "-noq")
	if msg, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("gltfpack: %w: %s", err, strings.TrimSpace(string(msg)))
	}
	return os.ReadFile(out)
}
