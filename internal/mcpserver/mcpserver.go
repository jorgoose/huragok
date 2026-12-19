// Package mcpserver exposes huragok's generation, optimization and viewer commands over MCP.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jorgoose/huragok/internal/create"
	"github.com/jorgoose/huragok/internal/display"
	"github.com/jorgoose/huragok/internal/optimize"
	"github.com/jorgoose/huragok/internal/view"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const instructions = "huragok sends one prompt or image to many 3D generation models in parallel and writes a GLB per model. Call list_models to see which models have keys. generate_3d starts a paid run and returns a job_id at once; use a separate out_dir for each input and set max_cost_usd to cap the estimated spend. Call get_run with that job_id and wait_seconds 50 until state is no longer running. Then call view_run to show the user every model side by side. optimize_glb reduces triangle counts and texture sizes."

type preparedRun interface {
	Models() []string
	Estimate() (float64, int)
	Run(context.Context) error
}

type server struct {
	ctx     context.Context
	prepare func(create.Options) (preparedRun, error)
	wg      sync.WaitGroup
	mu      sync.Mutex
	jobs    map[string]*job
	nextID  int
	viewers map[string]string // absolute out_dir to URL
}

type job struct {
	id, outDir string
	started    time.Time
	models     []string
	done       chan struct{}

	mu         sync.Mutex
	status     map[string]string
	state, err string
	elapsed    time.Duration
	run        map[string]any
}

func newServer(ctx context.Context, prepare func(create.Options) (preparedRun, error)) *server {
	return &server{ctx: ctx, prepare: prepare, jobs: make(map[string]*job), viewers: make(map[string]string)}
}

func prepareRun(o create.Options) (preparedRun, error) { return create.Prepare(o) }

// Serve runs until the client disconnects or ctx ends, then cancels running jobs and waits for run.json.
func Serve(ctx context.Context, t mcp.Transport) error {
	display.SetOutput(os.Stderr)
	jobsCtx, cancel := context.WithCancel(ctx)
	s := newServer(jobsCtx, prepareRun)
	switch t.(type) {
	case *mcp.StdioTransport, *mcp.IOTransport:
		t = pipeTransport{Transport: t, cancelJobs: cancel}
	}
	err := s.mcpServer().Run(ctx, t)
	cancel()
	s.wg.Wait()
	return err
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "devel"
}

func (s *server) mcpServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "huragok", Title: "huragok", Version: version()}, &mcp.ServerOptions{Instructions: instructions})
	ptr := func(b bool) *bool { return &b }
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_models",
		Description: "List every model huragok can run: whether it takes text and/or images, its price, the env vars it needs and whether they are set, and where to get a key (signup_url; affiliate marks affiliate links).",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, listModels)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "generate_3d",
		Description: "Start a paid run: send one prompt or one image to every selected 3D model in parallel. Returns a job_id immediately; follow it with get_run. Results land in out_dir as <model>.glb plus run.json.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(true)},
	}, s.generate)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_run",
		Description: "Get each model's progress or the finished run.json. Wait up to 50 seconds for completion.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.getRun)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "optimize_glb",
		Description: "Reduce triangle counts and/or texture sizes in an existing GLB. Writes a separate file.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false)},
	}, optimizeGLB)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "view_run",
		Description: "Serve a run's comparison page on localhost and open it in the browser unless no_open is set.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.viewRun)
	return srv
}

type modelsOutput struct {
	Models []create.ModelInfo `json:"models"`
}

func listModels(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, modelsOutput, error) {
	return nil, modelsOutput{Models: create.Models()}, nil
}

type generateInput struct {
	Prompt         string   `json:"prompt,omitempty" jsonschema:"Text description of the 3D model, instead of image_path"`
	ImagePath      string   `json:"image_path,omitempty" jsonschema:"Send this PNG or JPEG to every model instead of a prompt (the CLI's --from)"`
	Concept        bool     `json:"concept,omitempty" jsonschema:"Generate a concept image from the prompt with OpenAI (needs HURAGOK_OPENAI_KEY) and send that image to every model"`
	Providers      []string `json:"providers,omitempty" jsonschema:"Models to run (see list_models), or fal:<endpoint>; default: every direct vendor with keys set, plus the default fal lineup when HURAGOK_FAL_KEY is set"`
	OutDir         string   `json:"out_dir,omitempty" jsonschema:"Directory for <model>.glb files, run.json and index.html (default huragok-out)"`
	Faces          int      `json:"faces,omitempty" jsonschema:"Simplify each model to at most this many triangles (needs gltfpack on PATH); the original is kept as <model>.source.glb"`
	MaxTexture     int      `json:"max_texture,omitempty" jsonschema:"Shrink each texture to at most this many pixels per side, re-encoding opaque ones as JPEG"`
	TimeoutMinutes int      `json:"timeout_minutes,omitempty" jsonschema:"Per-model time limit in minutes (default 10)"`
	MaxCostUSD     *float64 `json:"max_cost_usd,omitempty" jsonschema:"Reject before submission if the estimated USD total exceeds this limit or a price is unknown (including a new concept image)"`
}

type generateOutput struct {
	JobID            string   `json:"job_id"`
	OutDir           string   `json:"out_dir"`
	Models           []string `json:"models"`
	EstimatedCostUSD float64  `json:"estimated_cost_usd,omitempty"`
	PricedModels     int      `json:"priced_models,omitempty"`
}

func outputDir(dir string) (string, error) {
	if dir == "" {
		dir = "huragok-out"
	}
	return filepath.Abs(dir)
}

func (s *server) generate(ctx context.Context, _ *mcp.CallToolRequest, in generateInput) (*mcp.CallToolResult, generateOutput, error) {
	dir, err := outputDir(in.OutDir)
	if err != nil {
		return nil, generateOutput{}, err
	}
	if in.ImagePath != "" {
		in.ImagePath, err = filepath.Abs(in.ImagePath)
		if err != nil {
			return nil, generateOutput{}, err
		}
	}
	if in.TimeoutMinutes == 0 {
		in.TimeoutMinutes = 10
	}
	if in.TimeoutMinutes < 0 || int64(in.TimeoutMinutes) > math.MaxInt64/int64(time.Minute) {
		return nil, generateOutput{}, errors.New("timeout_minutes must be a positive duration")
	}
	j := &job{outDir: dir, done: make(chan struct{}), status: make(map[string]string)}
	opts := create.Options{
		Prompt: in.Prompt, ImagePath: in.ImagePath, Concept: in.Concept, Providers: in.Providers,
		OutDir: dir, Timeout: time.Duration(in.TimeoutMinutes) * time.Minute, MaxCostUSD: in.MaxCostUSD,
		Optimize: optimize.Options{Faces: in.Faces, MaxTexture: in.MaxTexture},
		OnStatus: func(model, status string) {
			j.mu.Lock()
			j.status[model] = status
			j.mu.Unlock()
		},
	}

	// Keep the directory check and registration atomic. Prepare only reads local inputs.
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, other := range s.jobs {
		if other.outDir == dir {
			select {
			case <-other.done:
			default:
				return nil, generateOutput{}, fmt.Errorf("a run is already writing to %s (job %s); wait for it with get_run or use another out_dir", dir, other.id)
			}
		}
	}
	p, err := s.prepare(opts)
	if err != nil {
		return nil, generateOutput{}, err
	}
	if err := ctx.Err(); err != nil {
		return nil, generateOutput{}, err
	}
	if err := s.ctx.Err(); err != nil {
		return nil, generateOutput{}, err
	}
	usd, priced := p.Estimate()
	s.nextID++
	j.id = fmt.Sprintf("run-%d", s.nextID)
	j.models = p.Models()
	j.started = time.Now()
	j.state = "running"
	s.jobs[j.id] = j
	s.wg.Go(func() { j.execute(s.ctx, p) })
	return nil, generateOutput{JobID: j.id, OutDir: dir, Models: j.models, EstimatedCostUSD: usd, PricedModels: priced}, nil
}

func (j *job) execute(ctx context.Context, p preparedRun) {
	err := p.Run(ctx)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.elapsed = time.Since(j.started)
	switch {
	case err == nil:
		j.state = "done"
	case errors.Is(err, create.ErrInterrupted):
		j.state = "cancelled"
	default:
		j.state, j.err = "failed", err.Error()
	}
	// Snapshot before releasing the directory: a later job may replace run.json.
	data, err := os.ReadFile(filepath.Join(j.outDir, "run.json"))
	if err == nil {
		err = json.Unmarshal(data, &j.run)
	}
	if err != nil {
		j.run = nil
		if j.err == "" && j.state != "cancelled" {
			j.err = "reading run.json: " + err.Error()
		}
	}
	close(j.done)
}

type getRunInput struct {
	JobID       string `json:"job_id" jsonschema:"Job ID returned by generate_3d"`
	WaitSeconds int    `json:"wait_seconds,omitempty" jsonschema:"Seconds to wait for completion (0 to 50; default 0)"`
}

type modelStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type runOutput struct {
	JobID          string         `json:"job_id"`
	State          string         `json:"state"`
	OutDir         string         `json:"out_dir"`
	ElapsedSeconds float64        `json:"elapsed_seconds"`
	Models         []modelStatus  `json:"models"`
	Error          string         `json:"error,omitempty"`
	Run            map[string]any `json:"run,omitempty"`
}

func (s *server) getRun(ctx context.Context, _ *mcp.CallToolRequest, in getRunInput) (*mcp.CallToolResult, runOutput, error) {
	s.mu.Lock()
	j := s.jobs[in.JobID]
	s.mu.Unlock()
	if j == nil {
		return nil, runOutput{}, fmt.Errorf("unknown job_id %q; jobs last only as long as this server process, and run.json in the run's out_dir holds the results of earlier runs", in.JobID)
	}
	if wait := min(50, max(0, in.WaitSeconds)); wait > 0 {
		select {
		case <-j.done:
		case <-time.After(time.Duration(wait) * time.Second):
		case <-ctx.Done():
			return nil, runOutput{}, ctx.Err()
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	elapsed := j.elapsed
	if j.state == "running" {
		elapsed = time.Since(j.started)
	}
	out := runOutput{JobID: j.id, State: j.state, OutDir: j.outDir, ElapsedSeconds: elapsed.Round(100 * time.Millisecond).Seconds(),
		Models: make([]modelStatus, len(j.models)), Error: j.err, Run: j.run}
	for i, name := range j.models {
		status, ok := j.status[name]
		if !ok {
			status = "starting"
		}
		out.Models[i] = modelStatus{Name: name, Status: status}
	}
	return nil, out, nil
}

type optimizeInput struct {
	Path       string `json:"path" jsonschema:"Path to the input GLB"`
	Output     string `json:"output,omitempty" jsonschema:"Output file (default <in>.opt.glb); must differ from the input"`
	Faces      int    `json:"faces,omitempty" jsonschema:"Maximum triangle count (needs gltfpack on PATH)"`
	MaxTexture int    `json:"max_texture,omitempty" jsonschema:"Maximum texture side in pixels (at least 64)"`
}

type optimizeOutput struct {
	Output          string `json:"output"`
	TrianglesBefore int    `json:"triangles_before"`
	TrianglesAfter  int    `json:"triangles_after"`
	BytesBefore     int    `json:"bytes_before"`
	BytesAfter      int    `json:"bytes_after"`
}

func optimizeGLB(ctx context.Context, _ *mcp.CallToolRequest, in optimizeInput) (*mcp.CallToolResult, optimizeOutput, error) {
	o := optimize.Options{Faces: in.Faces, MaxTexture: in.MaxTexture}
	if !o.Enabled() {
		return nil, optimizeOutput{}, errors.New("give faces and/or max_texture")
	}
	r, err := optimize.File(ctx, in.Path, in.Output, o)
	if err != nil {
		return nil, optimizeOutput{}, err
	}
	path, err := filepath.Abs(r.Output)
	if err != nil {
		return nil, optimizeOutput{}, err
	}
	return nil, optimizeOutput{Output: path, TrianglesBefore: r.TrianglesBefore, TrianglesAfter: r.TrianglesAfter,
		BytesBefore: r.BytesBefore, BytesAfter: r.BytesAfter}, nil
}

type viewInput struct {
	OutDir string `json:"out_dir,omitempty" jsonschema:"Run directory containing run.json (default huragok-out)"`
	NoOpen bool   `json:"no_open,omitempty" jsonschema:"Return the URL without opening a browser"`
}

type viewOutput struct {
	URL       string `json:"url"`
	Opened    bool   `json:"opened"`
	OpenError string `json:"open_error,omitempty"`
}

func (s *server) viewRun(_ context.Context, _ *mcp.CallToolRequest, in viewInput) (*mcp.CallToolResult, viewOutput, error) {
	dir, err := outputDir(in.OutDir)
	if err != nil {
		return nil, viewOutput{}, err
	}
	url, err := s.viewer(dir)
	if err != nil {
		return nil, viewOutput{}, err
	}
	out := viewOutput{URL: url}
	if !in.NoOpen {
		if err := view.OpenBrowser(url); err != nil {
			out.OpenError = err.Error()
		} else {
			out.Opened = true
		}
	}
	return nil, out, nil
}

func (s *server) viewer(dir string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if url, ok := s.viewers[dir]; ok {
		return url, nil
	}
	srv, err := view.Listen(dir)
	if err != nil {
		return "", err
	}
	s.viewers[dir] = srv.URL
	s.wg.Go(func() {
		if err := srv.Serve(s.ctx); err != nil {
			s.mu.Lock()
			delete(s.viewers, dir)
			s.mu.Unlock()
			fmt.Fprintf(os.Stderr, "viewer %s: %v\n", dir, err)
		}
	})
	return srv.URL, nil
}
