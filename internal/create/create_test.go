package create

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jorgoose/huragok/internal/display"
	"github.com/jorgoose/huragok/internal/provider"
)

var providerEnvVars = []string{
	"HURAGOK_HUNYUAN_SECRET_ID",
	"HURAGOK_HUNYUAN_SECRET_KEY",
	"HURAGOK_MESHY_KEY",
	"HURAGOK_TRIPO_KEY",
	"HURAGOK_RODIN_KEY",
}

func clearProviderEnv(t *testing.T) {
	for _, k := range providerEnvVars {
		t.Setenv(k, "")
	}
}

func providerNames(ps []provider.Provider) []string {
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.Name()
	}
	return names
}

func TestSelectProvidersNoKeys(t *testing.T) {
	clearProviderEnv(t)
	_, err := selectProviders(nil)
	want := "no provider keys set; set at least one of HURAGOK_HUNYUAN_SECRET_ID+HURAGOK_HUNYUAN_SECRET_KEY, HURAGOK_MESHY_KEY, HURAGOK_TRIPO_KEY, HURAGOK_RODIN_KEY"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestSelectProvidersFromEnv(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("HURAGOK_TRIPO_KEY", "t")
	t.Setenv("HURAGOK_MESHY_KEY", "m")
	t.Setenv("HURAGOK_HUNYUAN_SECRET_ID", "only-half") // hunyuan needs both values

	ps, err := selectProviders(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := providerNames(ps); !reflect.DeepEqual(got, []string{"meshy", "tripo"}) {
		t.Errorf("got %v, want [meshy tripo]", got)
	}
}

func TestSelectProvidersExplicit(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("HURAGOK_TRIPO_KEY", "t")

	_, err := selectProviders([]string{"tripo", "nope"})
	if want := `unknown provider "nope" (valid: hunyuan, meshy, tripo, rodin)`; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}

	_, err = selectProviders([]string{"rodin"})
	if want := "provider rodin needs HURAGOK_RODIN_KEY"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}

	_, err = selectProviders([]string{"hunyuan"})
	if want := "provider hunyuan needs HURAGOK_HUNYUAN_SECRET_ID and HURAGOK_HUNYUAN_SECRET_KEY"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}

	ps, err := selectProviders([]string{"tripo", "tripo"})
	if err != nil {
		t.Fatal(err)
	}
	if got := providerNames(ps); !reflect.DeepEqual(got, []string{"tripo"}) {
		t.Errorf("got %v, want [tripo]", got)
	}
}

type fakeProvider struct {
	name     string
	generate func(ctx context.Context, in provider.Input, progress func(string)) (provider.Result, error)
}

func (f fakeProvider) Name() string { return f.name }

func (f fakeProvider) Generate(ctx context.Context, in provider.Input, progress func(string)) (provider.Result, error) {
	return f.generate(ctx, in, progress)
}

func failing(name string) fakeProvider {
	return fakeProvider{name, func(context.Context, provider.Input, func(string)) (provider.Result, error) {
		return provider.Result{TaskID: "t-bad"}, errors.New("boom")
	}}
}

func succeeding(name, glb string) fakeProvider {
	return fakeProvider{name, func(context.Context, provider.Input, func(string)) (provider.Result, error) {
		return provider.Result{GLB: []byte(glb), Cost: "$0.20", TaskID: "t-ok"}, nil
	}}
}

func runWith(t *testing.T, dir, prompt string, ps ...provider.Provider) error {
	t.Helper()
	return run(context.Background(), Options{Prompt: prompt, OutDir: dir, Timeout: time.Second}, ps, nil, nil)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func resultProviders(rf runFile) []string {
	names := make([]string, len(rf.Results))
	for i, r := range rf.Results {
		names[i] = r.Provider
	}
	return names
}

func readRunFile(t *testing.T, dir string) runFile {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rf runFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	return rf
}

func TestRunPartialFailure(t *testing.T) {
	dir := t.TempDir()
	if err := runWith(t, dir, "crate", succeeding("ok", "glTF fake"), failing("bad")); err != nil {
		t.Fatal(err)
	}

	if data, err := os.ReadFile(filepath.Join(dir, "ok.glb")); err != nil || string(data) != "glTF fake" {
		t.Errorf("ok.glb = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bad.glb")); !os.IsNotExist(err) {
		t.Errorf("bad.glb should not exist (stat err %v)", err)
	}

	rf := readRunFile(t, dir)
	if rf.Prompt != "crate" {
		t.Errorf("prompt = %q", rf.Prompt)
	}
	if _, err := time.Parse(time.RFC3339, rf.CreatedAt); err != nil {
		t.Errorf("created_at %q: %v", rf.CreatedAt, err)
	}
	for i := range rf.Results {
		rf.Results[i].Seconds = 0
	}
	want := []runOutcome{
		{Provider: "ok", Status: "ok", File: "ok.glb", Cost: "$0.20", TaskID: "t-ok"},
		{Provider: "bad", Status: "failed", TaskID: "t-bad", Error: "boom"},
	}
	if !reflect.DeepEqual(rf.Results, want) {
		t.Errorf("results = %+v, want %+v", rf.Results, want)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		files = append(files, e.Name())
	}
	if want := []string{"ok.glb", "run.json"}; !reflect.DeepEqual(files, want) {
		t.Errorf("out-dir holds %v, want %v", files, want)
	}
}

func TestRunRerunSamePromptKeepsOldModel(t *testing.T) {
	dir := t.TempDir()
	if err := runWith(t, dir, "crate", succeeding("a", "glTF a"), succeeding("b", "glTF one")); err != nil {
		t.Fatal(err)
	}
	first := readRunFile(t, dir)

	err := runWith(t, dir, "crate", failing("b"))
	if err == nil || err.Error() != "all 1 providers failed" {
		t.Fatalf("got %v, want all 1 providers failed", err)
	}
	if got := readFile(t, filepath.Join(dir, "b.glb")); got != "glTF one" {
		t.Errorf("b.glb = %q, want run 1's model", got)
	}

	rf := readRunFile(t, dir)
	if got := resultProviders(rf); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("providers = %v, want [a b]", got)
	}
	if b := rf.Results[1]; b.Status != "ok" || b.File != "b.glb" || b.LastError != "boom (task t-bad)" {
		t.Errorf("b = %+v, want ok with last_error", b)
	}
	if rf.CreatedAt != first.CreatedAt {
		t.Errorf("created_at changed: %q -> %q", first.CreatedAt, rf.CreatedAt)
	}
	if _, err := time.Parse(time.RFC3339, rf.UpdatedAt); err != nil {
		t.Errorf("updated_at %q: %v", rf.UpdatedAt, err)
	}
}

func TestRunRerunAddsVendor(t *testing.T) {
	dir := t.TempDir()
	if err := runWith(t, dir, "crate", succeeding("a", "glTF a")); err != nil {
		t.Fatal(err)
	}
	if err := runWith(t, dir, "crate", succeeding("b", "glTF b")); err != nil {
		t.Fatal(err)
	}
	if got := resultProviders(readRunFile(t, dir)); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("providers = %v, want [a b]", got)
	}
	for _, f := range []string{"a.glb", "b.glb"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
}

func TestRunDifferentPromptClears(t *testing.T) {
	dir := t.TempDir()
	if err := runWith(t, dir, "x", succeeding("a", "glTF a")); err != nil {
		t.Fatal(err)
	}
	if err := runWith(t, dir, "y", succeeding("b", "glTF b")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.glb")); !os.IsNotExist(err) {
		t.Errorf("a.glb should be gone (stat err %v)", err)
	}
	rf := readRunFile(t, dir)
	if rf.Prompt != "y" || !reflect.DeepEqual(resultProviders(rf), []string{"b"}) {
		t.Errorf("run.json = %+v, want prompt y with only b", rf)
	}
}

func TestRunCancelled(t *testing.T) {
	dir := t.TempDir()
	slow := fakeProvider{"slow", func(ctx context.Context, _ provider.Input, _ func(string)) (provider.Result, error) {
		<-ctx.Done()
		return provider.Result{TaskID: "t-slow"}, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(20*time.Millisecond, cancel)

	err := run(ctx, Options{Prompt: "crate", OutDir: dir, Timeout: time.Minute}, []provider.Provider{slow}, nil, nil)
	if !errors.Is(err, ErrInterrupted) {
		t.Fatalf("got %v, want ErrInterrupted", err)
	}
	rf := readRunFile(t, dir)
	if len(rf.Results) != 1 {
		t.Fatalf("results = %+v", rf.Results)
	}
	if r := rf.Results[0]; r.Status != "cancelled" || r.Error != "slow: cancelled" || r.TaskID != "t-slow" {
		t.Errorf("result = %+v", r)
	}
}

func TestRunHeartbeat(t *testing.T) {
	oldInterval := heartbeatInterval
	heartbeatInterval = 5 * time.Millisecond
	var buf bytes.Buffer
	display.SetOutput(&buf)
	t.Cleanup(func() {
		heartbeatInterval = oldInterval
		display.SetOutput(os.Stdout)
	})

	slow := fakeProvider{"slow", func(_ context.Context, _ provider.Input, progress func(string)) (provider.Result, error) {
		progress("45%")
		time.Sleep(100 * time.Millisecond)
		return provider.Result{GLB: []byte("glTF slow")}, nil
	}}
	if err := runWith(t, t.TempDir(), "crate", slow); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "slow 45%") {
		t.Errorf("output lacks heartbeat:\n%s", buf.String())
	}
}

func TestRunAllFailed(t *testing.T) {
	dir := t.TempDir()
	err := run(context.Background(), Options{Prompt: "crate", OutDir: dir, Timeout: time.Second},
		[]provider.Provider{failing("a"), failing("b")}, nil, nil)
	if err == nil || err.Error() != "all 2 providers failed" {
		t.Fatalf("got %v, want all 2 providers failed", err)
	}
	if rf := readRunFile(t, dir); len(rf.Results) != 2 {
		t.Errorf("run.json results = %+v", rf.Results)
	}
}

func TestRunTimeout(t *testing.T) {
	dir := t.TempDir()
	slow := fakeProvider{"slow", func(ctx context.Context, _ provider.Input, _ func(string)) (provider.Result, error) {
		<-ctx.Done()
		return provider.Result{}, ctx.Err()
	}}
	run(context.Background(), Options{Prompt: "crate", OutDir: dir, Timeout: 10 * time.Millisecond},
		[]provider.Provider{slow}, nil, nil)

	rf := readRunFile(t, dir)
	if len(rf.Results) != 1 || rf.Results[0].Status != "failed" || rf.Results[0].Error != "slow: timed out after 10ms" {
		t.Errorf("results = %+v", rf.Results)
	}
}

// pngImage returns a loaded blank w×h PNG.
func pngImage(t *testing.T, w, h int) provider.Image {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	img, err := provider.LoadImage(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return img
}

type fakeConcept struct {
	calls *int
	img   provider.Image
	err   error
}

func (fakeConcept) Model() string { return "fake-image" }

func (f fakeConcept) Generate(context.Context, string) (provider.Image, error) {
	*f.calls++
	return f.img, f.err
}

// captureOutput sends display output to a buffer for the rest of the test.
func captureOutput(t *testing.T) *bytes.Buffer {
	var buf bytes.Buffer
	display.SetOutput(&buf)
	t.Cleanup(func() { display.SetOutput(os.Stdout) })
	return &buf
}

func readRunJSON(t *testing.T, dir string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "run.json"))), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRunFromImage(t *testing.T) {
	dir := t.TempDir()
	img := pngImage(t, 8, 8)
	var got provider.Input
	rec := fakeProvider{"a", func(_ context.Context, in provider.Input, _ func(string)) (provider.Result, error) {
		got = in
		return provider.Result{GLB: []byte("glTF a")}, nil
	}}
	opts := Options{ImagePath: "shots/crate.png", OutDir: dir, Timeout: time.Second}
	if err := run(context.Background(), opts, []provider.Provider{rec}, &img, nil); err != nil {
		t.Fatal(err)
	}

	if got.Image == nil || got.Prompt != "" || !bytes.Equal(got.Image.Data, img.Data) {
		t.Errorf("provider got prompt %q image %v, want only the image", got.Prompt, got.Image != nil)
	}
	if data := readFile(t, filepath.Join(dir, "input.png")); data != string(img.Data) {
		t.Error("input.png differs from the image")
	}
	if _, ok := readRunJSON(t, dir)["prompt"]; ok {
		t.Error("run.json has a prompt key")
	}
	sum := sha256.Sum256(img.Data)
	want := &runImage{File: "input.png", Source: "file", Path: "shots/crate.png", SHA256: hex.EncodeToString(sum[:])}
	if rf := readRunFile(t, dir); !reflect.DeepEqual(rf.Image, want) {
		t.Errorf("image = %+v, want %+v", rf.Image, want)
	}
}

func TestRunConceptReused(t *testing.T) {
	dir := t.TempDir()
	buf := captureOutput(t)
	calls := 0
	concept := fakeConcept{calls: &calls, img: pngImage(t, 8, 8)}
	opts := Options{Prompt: "crate", Concept: true, OutDir: dir, Timeout: time.Second}

	if err := run(context.Background(), opts, []provider.Provider{succeeding("a", "glTF a"), failing("b")}, nil, concept); err != nil {
		t.Fatal(err)
	}
	first := readFile(t, filepath.Join(dir, "concept.png"))
	if err := run(context.Background(), opts, []provider.Provider{succeeding("b", "glTF b")}, nil, concept); err != nil {
		t.Fatal(err)
	}

	if calls != 1 {
		t.Errorf("concept generated %d times, want 1", calls)
	}
	if readFile(t, filepath.Join(dir, "concept.png")) != first {
		t.Error("concept.png changed")
	}
	rf := readRunFile(t, dir)
	if got := resultProviders(rf); !reflect.DeepEqual(got, []string{"a", "b"}) || rf.Results[0].Status != "ok" || rf.Results[1].Status != "ok" {
		t.Errorf("results = %+v, want a and b ok", rf.Results)
	}
	if rf.Image == nil || rf.Image.Source != "concept" || rf.Image.Model != "fake-image" {
		t.Errorf("image = %+v", rf.Image)
	}
	if !strings.Contains(buf.String(), "Reusing concept image") {
		t.Errorf("output lacks reuse notice:\n%s", buf.String())
	}
}

func TestRunConceptFailureKeepsPrevious(t *testing.T) {
	dir := t.TempDir()
	if err := runWith(t, dir, "crate", succeeding("a", "glTF a")); err != nil {
		t.Fatal(err)
	}
	calls := 0
	boom := errors.New("openai: generating concept image: HTTP 500")
	opts := Options{Prompt: "crate", Concept: true, OutDir: dir, Timeout: time.Second}
	err := run(context.Background(), opts, []provider.Provider{succeeding("b", "glTF b")}, nil, fakeConcept{calls: &calls, err: boom})
	if err != boom {
		t.Fatalf("got %v, want %v", err, boom)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.glb")); err != nil {
		t.Errorf("a.glb should survive: %v", err)
	}
	if rf := readRunFile(t, dir); rf.Image != nil || !reflect.DeepEqual(resultProviders(rf), []string{"a"}) {
		t.Errorf("run.json = %+v, want run 1 unchanged", rf)
	}
}

func TestRunNewImageClears(t *testing.T) {
	dir := t.TempDir()
	a, b := pngImage(t, 8, 8), pngImage(t, 9, 9)
	opts := Options{ImagePath: "x.png", OutDir: dir, Timeout: time.Second}
	if err := run(context.Background(), opts, []provider.Provider{succeeding("a", "glTF a")}, &a, nil); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), opts, []provider.Provider{succeeding("b", "glTF b")}, &b, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.glb")); !os.IsNotExist(err) {
		t.Errorf("a.glb should be gone (stat err %v)", err)
	}
	if readFile(t, filepath.Join(dir, "input.png")) != string(b.Data) {
		t.Error("input.png should hold image B")
	}
	if got := resultProviders(readRunFile(t, dir)); !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("providers = %v, want [b]", got)
	}
}

func TestRunArgErrors(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("HURAGOK_OPENAI_KEY", "")
	notImage := filepath.Join(t.TempDir(), "README.md")
	if err := os.WriteFile(notImage, []byte("# huragok\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		opts Options
		want string
	}{
		{Options{Prompt: "crate", Concept: true, ImagePath: "x.png"}, "--concept and --from can't be combined"},
		{Options{Prompt: "crate", ImagePath: "x.png"}, "--from sends only the image; drop the prompt"},
		{Options{}, "give a prompt, or --from <image>"},
		{Options{Prompt: "crate", Concept: true}, "--concept needs HURAGOK_OPENAI_KEY"},
		{Options{ImagePath: notImage}, "--from " + notImage + ": image must be a PNG or JPEG file"},
	}
	for _, tt := range tests {
		tt.opts.OutDir = t.TempDir()
		if err := Run(context.Background(), tt.opts); err == nil || err.Error() != tt.want {
			t.Errorf("Run(%+v) = %v, want %q", tt.opts, err, tt.want)
		}
	}
}
