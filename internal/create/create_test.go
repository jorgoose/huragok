package create

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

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
	generate func(ctx context.Context) (provider.Result, error)
}

func (f fakeProvider) Name() string { return f.name }

func (f fakeProvider) Generate(ctx context.Context, _ string) (provider.Result, error) {
	return f.generate(ctx)
}

func failing(name string) fakeProvider {
	return fakeProvider{name, func(context.Context) (provider.Result, error) { return provider.Result{}, errors.New("boom") }}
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
	ok := fakeProvider{"ok", func(context.Context) (provider.Result, error) {
		return provider.Result{GLB: []byte("glTF fake"), Cost: "$0.20"}, nil
	}}
	err := run(context.Background(), Options{Prompt: "crate", OutDir: dir, Timeout: time.Second},
		[]provider.Provider{ok, failing("bad")})
	if err != nil {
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
		{Provider: "ok", Status: "ok", File: "ok.glb", Cost: "$0.20"},
		{Provider: "bad", Status: "failed", Error: "boom"},
	}
	if !reflect.DeepEqual(rf.Results, want) {
		t.Errorf("results = %+v, want %+v", rf.Results, want)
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
	slow := fakeProvider{"slow", func(ctx context.Context) (provider.Result, error) {
		<-ctx.Done()
		return provider.Result{}, ctx.Err()
	}}
	run(context.Background(), Options{Prompt: "crate", OutDir: dir, Timeout: 10 * time.Millisecond},
		[]provider.Provider{slow})

	rf := readRunFile(t, dir)
	if len(rf.Results) != 1 || rf.Results[0].Error != "slow: timed out after 10ms" {
		t.Errorf("results = %+v", rf.Results)
	}
}
