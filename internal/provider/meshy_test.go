package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fastPolling(t *testing.T) {
	old := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = old })
}

func serveFakeGLB(w http.ResponseWriter) {
	w.Write([]byte("glTF fake"))
}

func TestMeshyGenerate(t *testing.T) {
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
		case r.Method == http.MethodPost && r.URL.Path == "/openapi/v2/text-to-3d":
			var body struct {
				Prompt        string   `json:"prompt"`
				AIModel       string   `json:"ai_model"`
				TextureModel  string   `json:"texture_model"`
				TargetFormats []string `json:"target_formats"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Prompt != "crate" || body.AIModel != "meshy-7.5" || body.TextureModel != "meshy-7" ||
				!reflect.DeepEqual(body.TargetFormats, []string{"glb"}) {
				t.Errorf("unexpected create body: %+v", body)
			}
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"id":"task-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/openapi/v2/tasks/task-1":
			polls++
			if polls == 1 {
				w.Write([]byte(`{"id":"task-1","status":"IN_PROGRESS"}`))
				return
			}
			w.Write([]byte(`{"id":"task-1","status":"SUCCEEDED","consumed_credits":30,"output":{"model_urls":{"glb":"` +
				server.URL + `/files/model.glb"}}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	res, err := Meshy{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), "crate")
	if err != nil {
		t.Fatal(err)
	}
	if string(res.GLB) != "glTF fake" || res.Cost != "30 credits" {
		t.Errorf("got GLB %q cost %q", res.GLB, res.Cost)
	}
	if polls != 2 {
		t.Errorf("polls = %d, want 2", polls)
	}
}

func TestMeshyTaskFailed(t *testing.T) {
	fastPolling(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"id":"task-1"}`))
			return
		}
		w.Write([]byte(`{"id":"task-1","status":"FAILED","task_error":{"message":"bad prompt"}}`))
	}))
	defer server.Close()

	_, err := Meshy{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), "crate")
	if err == nil || !strings.Contains(err.Error(), "bad prompt") {
		t.Fatalf("expected task failure, got %v", err)
	}
}
