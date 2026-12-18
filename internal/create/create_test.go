package create

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	generate func(ctx context.Context, progress func(string)) (provider.Result, error)
}

func (f fakeProvider) Name() string { return f.name }

func (f fakeProvider) Generate(ctx context.Context, _ string, progress func(string)) (provider.Result, error) {
	return f.generate(ctx, progress)
}

func failing(name string) fakeProvider {
	return fakeProvider{name, func(context.Context, func(string)) (provider.Result, error) {
		return provider.Result{TaskID: "t-bad"}, errors.New("boom")
	}}
}

func succeeding(name, glb string) fakeProvider {
	return fakeProvider{name, func(context.Context, func(string)) (provider.Result, error) {
		return provider.Result{GLB: []byte(glb), Cost: "$0.20", TaskID: "t-ok"}, nil
	}}
}

func runWith(t *testing.T, dir, prompt string, ps ...provider.Provider) error {
	t.Helper()
	return run(context.Background(), Options{Prompt: prompt, OutDir: dir, Timeout: time.Second}, ps)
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
	slow := fakeProvider{"slow", func(ctx context.Context, _ func(string)) (provider.Result, error) {
		<-ctx.Done()
		return provider.Result{TaskID: "t-slow"}, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(20*time.Millisecond, cancel)

	err := run(ctx, Options{Prompt: "crate", OutDir: dir, Timeout: time.Minute}, []provider.Provider{slow})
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

	slow := fakeProvider{"slow", func(_ context.Context, progress func(string)) (provider.Result, error) {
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
		[]provider.Provider{failing("a"), failing("b")})
	if err == nil || err.Error() != "all 2 providers failed" {
		t.Fatalf("got %v, want all 2 providers failed", err)
	}
	if rf := readRunFile(t, dir); len(rf.Results) != 2 {
		t.Errorf("run.json results = %+v", rf.Results)
	}
}

func TestRunTimeout(t *testing.T) {
	dir := t.TempDir()
	slow := fakeProvider{"slow", func(ctx context.Context, _ func(string)) (provider.Result, error) {
		<-ctx.Done()
		return provider.Result{}, ctx.Err()
	}}
	run(context.Background(), Options{Prompt: "crate", OutDir: dir, Timeout: 10 * time.Millisecond},
		[]provider.Provider{slow})

	rf := readRunFile(t, dir)
	if len(rf.Results) != 1 || rf.Results[0].Status != "failed" || rf.Results[0].Error != "slow: timed out after 10ms" {
		t.Errorf("results = %+v", rf.Results)
	}
}
