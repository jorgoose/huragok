package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestTripoGenerate(t *testing.T) {
	fastPolling(t)
	polls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/files/model.glb" {
			serveFakeGLB(w)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer k" {
			t.Errorf("Authorization = %q", got)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/generation/text-to-model":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body["model"] != "v3.1-20260211" || body["prompt"] != "crate" {
				t.Errorf("unexpected create body: %v", body)
			}
			w.Write([]byte(`{"code":0,"data":{"task_id":"t1"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/tasks/t1":
			polls++
			if polls == 1 {
				w.Write([]byte(`{"code":0,"data":{"status":"running","progress":40}}`))
				return
			}
			w.Write([]byte(`{"code":0,"data":{"status":"success","progress":100,"cost_amount":"0.20","output":{"model_url":"` +
				server.URL + `/files/model.glb"}}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	progress, got := recordProgress()
	res, err := Tripo{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), "crate", progress)
	if err != nil {
		t.Fatal(err)
	}
	if string(res.GLB) != "glTF fake" || res.Cost != "$0.20" || res.TaskID != "t1" {
		t.Errorf("got GLB %q cost %q task %q", res.GLB, res.Cost, res.TaskID)
	}
	if !slices.Contains(*got, "40%") {
		t.Errorf("progress = %v, want 40%%", *got)
	}
	if polls != 2 {
		t.Errorf("polls = %d, want 2", polls)
	}
}

func TestTripoCreateErrorCode(t *testing.T) {
	fastPolling(t)
	polls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			polls++
		}
		w.Write([]byte(`{"code":2010,"message":"insufficient balance"}`))
	}))
	defer server.Close()

	_, err := Tripo{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), "crate", noProgress)
	if err == nil || !strings.Contains(err.Error(), "insufficient balance") {
		t.Fatalf("expected balance error, got %v", err)
	}
	if polls != 0 {
		t.Errorf("polls = %d, want 0", polls)
	}
}
