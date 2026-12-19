package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func invoke(t *testing.T, ctx context.Context, code int, args ...string) createResult {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = stdout; f.Close() }()
	got := execute(ctx, append([]string{"create"}, args...))
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	var result createResult
	if err := json.Unmarshal(data, &result); err != nil || got != code {
		t.Fatalf("%v: exit %d, want %d, JSON error %v, stdout: %s", args, got, code, err, data)
	}
	return result
}

func TestJSONPreflight(t *testing.T) {
	t.Setenv("HURAGOK_FAL_KEY", "test")
	t.Setenv("HURAGOK_OPENAI_KEY", "test")
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = transport(func(*http.Request) (*http.Response, error) { panic("preflight sent a request") })
	for _, flags := range [][]string{
		{"--timeout", "bad"}, {"--bad-flag"}, {"--max-cost", "-1"}, {"--max-cost", "NaN"}, {"--max-cost", "Inf"},
		{"--max-cost", "0"}, {"--max-cost", "0.3749"}, {"--max-cost", "10", "--concept"},
	} {
		dir := filepath.Join(t.TempDir(), "new")
		args := append([]string{"crate", "--providers", "fal-hunyuan", "--out-dir", dir}, flags...)
		r := invoke(t, t.Context(), 2, append(args, "--json")...)
		if r.Status != "failed" || r.Error == nil || r.Error.Category != "config" || r.Error.Stage != "setup" || r.Error.Message == "" {
			t.Fatalf("%v: %+v", flags, r)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("%v created output", flags)
		}
	}
}

func TestJSONCurrentAttempt(t *testing.T) {
	t.Setenv("HURAGOK_FAL_KEY", "test")
	dir := t.TempDir()
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	synctest.Test(t, func(t *testing.T) {
		status := 200
		http.DefaultTransport = transport(func(req *http.Request) (*http.Response, error) {
			code, body := 200, ""
			switch req.URL.Path {
			case "/tripo3d/h3.1/text-to-3d":
				code = status
				body = `{"request_id":"one","status_url":"https://example.test/status","response_url":"https://example.test/result"}`
			case "/status":
				body = `{"status":"COMPLETED"}`
			case "/result":
				body = `{"model_mesh":{"url":"https://example.test/model"}}`
			case "/model":
				body = "glTF test"
			case "/fal-ai/hyper3d/rodin/v2.5/text-to-3d":
				code = 400
			default:
				panic(req.URL.Path)
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		args := []string{"crate", "--out-dir", dir, "--json", "--max-cost", "0.60", "--providers"}
		first := invoke(t, t.Context(), 0, append(args, "fal-tripo,fal-rodin")...)
		if first.Status != "complete" || first.RunID == "" || first.Output != dir || first.EstimatedCostUSD != 0.60 || len(first.Results) != 2 || first.Results[0].File != "fal-tripo.glb" || first.Results[1].Category != "stage" {
			t.Fatalf("partial success: %+v", first)
		}
		for _, tc := range []struct {
			http, exit int
			category   string
		}{{429, 3, "network"}, {503, 3, "network"}, {400, 1, "stage"}} {
			status = tc.http
			r := invoke(t, t.Context(), tc.exit, append(args, "fal-tripo")...)
			if r.Status != "failed" || r.Error == nil || r.Error.Category != tc.category || r.Error.Stage != "models" || len(r.Results) != 1 || r.Results[0].Status != "failed" || r.RunID == first.RunID {
				t.Fatalf("retry: %+v", r)
			}
			data, err := os.ReadFile(filepath.Join(dir, "run.json"))
			var saved createResult
			if err != nil || json.Unmarshal(data, &saved) != nil || saved.RunID != r.RunID || saved.EstimatedCostUSD != 0.20 || len(saved.Results) != 2 || saved.Results[0].Status != "ok" || saved.Results[0].LastError == "" {
				t.Fatalf("saved: %s, %v", data, err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		r := invoke(t, ctx, 130, append(args, "fal-tripo")...)
		if r.Error == nil || r.Error.Category != "cancelled" || r.Results[0].Status != "cancelled" {
			t.Fatalf("cancel: %+v", r)
		}
	})
}
