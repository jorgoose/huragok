package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jorgoose/huragok/internal/create"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, s *server) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := s.mcpServer().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ss.Close()
		s.wg.Wait()
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func result[T any](t *testing.T, cs *mcp.ClientSession, name string, args any) T {
	t.Helper()
	res := call(t, cs, name, args)
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		t.Fatalf("%s: %s", name, text)
	}
	var out T
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: %v decoding %s", name, err, text)
	}
	return out
}

func wantError(t *testing.T, cs *mcp.ClientSession, name string, args any, prefix string) {
	t.Helper()
	res := call(t, cs, name, args)
	text := res.Content[0].(*mcp.TextContent).Text
	if !res.IsError || !strings.HasPrefix(text, prefix) {
		t.Fatalf("%s: want tool error starting %q, got %s", name, prefix, text)
	}
}

type fakeRun struct {
	opts             create.Options
	started, release chan struct{}
	fail             bool
}

func newFake() *fakeRun {
	return &fakeRun{started: make(chan struct{}), release: make(chan struct{})}
}

func (f *fakeRun) prepare(opts create.Options) (preparedRun, error) {
	f.opts = opts
	return f, nil
}

func (*fakeRun) Models() []string         { return []string{"a", "b"} }
func (*fakeRun) Estimate() (float64, int) { return 0.6, 2 }

func (f *fakeRun) Run(ctx context.Context) error {
	f.opts.OnStatus("a", "45%")
	close(f.started)
	select {
	case <-ctx.Done():
		return create.ErrInterrupted
	case <-f.release:
	}
	data := []byte(`{"results":[{"provider":"a","status":"ok","file":"a.glb"}]}`)
	if err := os.WriteFile(filepath.Join(f.opts.OutDir, "run.json"), data, 0644); err != nil {
		return err
	}
	if f.fail {
		return errors.New("all 2 providers failed")
	}
	f.opts.OnStatus("a", "ok")
	return nil
}

func TestListModels(t *testing.T) {
	cs := connect(t, newServer(t.Context(), prepareRun))
	out := result[modelsOutput](t, cs, "list_models", struct{}{})
	var signup string
	for _, m := range create.Models() {
		if m.Name == "tripo" {
			signup = m.SignupURL
		}
	}
	for _, m := range out.Models {
		if m.Name == "tripo" {
			if m.Affiliate || m.SignupURL == "" || m.SignupURL != signup {
				t.Fatalf("tripo signup: %+v", m)
			}
			return
		}
	}
	t.Fatal("missing tripo")
}

func TestGenerateAndGetRun(t *testing.T) {
	f := newFake()
	dir := t.TempDir()
	cs := connect(t, newServer(t.Context(), f.prepare))
	job := result[generateOutput](t, cs, "generate_3d", generateInput{Prompt: "crate", OutDir: dir})
	if job.JobID == "" || job.OutDir != dir || !reflect.DeepEqual(job.Models, []string{"a", "b"}) || job.EstimatedCostUSD != 0.6 || job.PricedModels != 2 {
		t.Fatalf("job: %+v", job)
	}
	select {
	case <-f.started:
	case <-time.After(2 * time.Second):
		t.Fatal("job never started")
	}
	for _, wait := range []int{0, -1} {
		live := result[runOutput](t, cs, "get_run", getRunInput{JobID: job.JobID, WaitSeconds: wait})
		want := []modelStatus{{"a", "45%"}, {"b", "starting"}}
		if live.State != "running" || !reflect.DeepEqual(live.Models, want) || live.Run != nil {
			t.Fatalf("live: %+v", live)
		}
	}
	close(f.release)
	done := result[runOutput](t, cs, "get_run", getRunInput{JobID: job.JobID, WaitSeconds: 5})
	if done.State != "done" || done.Error != "" || done.Models[0].Status != "ok" || done.Run["results"].([]any)[0].(map[string]any)["provider"] != "a" {
		t.Fatalf("finished: %+v", done)
	}
}

func TestSameOutDir(t *testing.T) {
	f := newFake()
	in := generateInput{Prompt: "crate", OutDir: t.TempDir()}
	cs := connect(t, newServer(t.Context(), f.prepare))
	job := result[generateOutput](t, cs, "generate_3d", in)
	in.OutDir += string(filepath.Separator) + "."
	wantError(t, cs, "generate_3d", in, "a run is already writing to "+job.OutDir+" (job "+job.JobID+")")
	close(f.release)
}

func TestFailedRun(t *testing.T) {
	f := newFake()
	f.fail = true
	close(f.release)
	dir := t.TempDir()
	cs := connect(t, newServer(t.Context(), f.prepare))
	job := result[generateOutput](t, cs, "generate_3d", generateInput{Prompt: "crate", OutDir: dir})
	out := result[runOutput](t, cs, "get_run", getRunInput{JobID: job.JobID, WaitSeconds: 51})
	if out.State != "failed" || out.Error != "all 2 providers failed" {
		t.Fatalf("failed: %+v", out)
	}
}

func TestUnknownJob(t *testing.T) {
	cs := connect(t, newServer(t.Context(), prepareRun))
	wantError(t, cs, "get_run", getRunInput{JobID: "run-99"}, `unknown job_id "run-99"`)
}

func TestNoProviderKeys(t *testing.T) {
	for _, key := range []string{"HURAGOK_HUNYUAN_SECRET_ID", "HURAGOK_HUNYUAN_SECRET_KEY", "HURAGOK_MESHY_KEY", "HURAGOK_TRIPO_KEY", "HURAGOK_RODIN_KEY", "HURAGOK_FAL_KEY"} {
		t.Setenv(key, "")
	}
	s := newServer(t.Context(), prepareRun)
	cs := connect(t, s)
	wantError(t, cs, "generate_3d", generateInput{Prompt: "crate"}, "no provider keys set")
	if len(s.jobs) != 0 {
		t.Fatal("rejected run registered a job")
	}
}

func TestCapRejectsBeforeJob(t *testing.T) {
	t.Setenv("HURAGOK_FAL_KEY", "test")
	s := newServer(t.Context(), prepareRun)
	cs := connect(t, s)
	limit := 0.0
	in := generateInput{Prompt: "crate", Providers: []string{"fal-tripo"}, OutDir: t.TempDir(), MaxCostUSD: &limit}
	wantError(t, cs, "generate_3d", in, "estimated cost $0.20 exceeds")
	limit = 10
	in.Providers = append(in.Providers, "fal:custom")
	wantError(t, cs, "generate_3d", in, "--max-cost cannot cover unknown USD prices: fal:custom")
	if len(s.jobs) != 0 {
		t.Fatal("rejected run registered a job")
	}
}

func TestViewRun(t *testing.T) {
	dir := t.TempDir()
	cs := connect(t, newServer(t.Context(), prepareRun))
	in := viewInput{OutDir: dir, NoOpen: true}
	wantError(t, cs, "view_run", in, dir+" has no run.json")
	const body = `{"results":[]}`
	if err := os.WriteFile(filepath.Join(dir, "run.json"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	out := result[viewOutput](t, cs, "view_run", in)
	if out.Opened || out.OpenError != "" {
		t.Fatalf("no_open: %+v", out)
	}
	resp, err := http.Get(out.URL + "run.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || string(data) != body {
		t.Fatalf("run.json: %s %q %v", resp.Status, data, err)
	}
	if again := result[viewOutput](t, cs, "view_run", in); again.URL != out.URL {
		t.Fatalf("new URL %q instead of %q", again.URL, out.URL)
	}
}

func TestShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := newFake()
	s := newServer(ctx, f.prepare)
	dir := t.TempDir()
	cs := connect(t, s)
	job := result[generateOutput](t, cs, "generate_3d", generateInput{Prompt: "crate", OutDir: dir})
	cancel()
	stopped := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not stop")
	}
	if state := s.jobs[job.JobID].state; state != "cancelled" {
		t.Fatalf("state: %s", state)
	}
}

func TestPipeEOFDrainsReplies(t *testing.T) {
	const requests = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"pipe","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_models","arguments":{}}}
`
	path := filepath.Join(t.TempDir(), "responses")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Serve(t.Context(), &mcp.IOTransport{Reader: io.NopCloser(strings.NewReader(requests)), Writer: out}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var replies [3]json.RawMessage
	for line := range strings.Lines(string(data)) {
		var msg struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatal(err)
		}
		replies[msg.ID] = msg.Result
	}
	if !strings.Contains(string(replies[1]), `"serverInfo"`) || !strings.Contains(string(replies[2]), `"signup_url"`) {
		t.Fatalf("incomplete responses: %s", data)
	}
}

func TestOptimizeNeedsTarget(t *testing.T) {
	cs := connect(t, newServer(t.Context(), prepareRun))
	wantError(t, cs, "optimize_glb", optimizeInput{Path: "m.glb"}, "give faces and/or max_texture")
}
