package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func fastPolling(t *testing.T) {
	oldPoll, oldRetry := pollInterval, retryDelay
	pollInterval, retryDelay = time.Millisecond, time.Millisecond
	t.Cleanup(func() { pollInterval, retryDelay = oldPoll, oldRetry })
}

func noProgress(string) {}

// recordProgress returns a progress func and the statuses it has seen.
func recordProgress() (func(string), *[]string) {
	var got []string
	return func(s string) { got = append(got, s) }, &got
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
			switch polls {
			case 1:
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			case 2:
				w.Write([]byte(`{"id":"task-1","status":"IN_PROGRESS","progress":45}`))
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

	progress, got := recordProgress()
	res, err := Meshy{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Prompt: "crate"}, progress)
	if err != nil {
		t.Fatal(err)
	}
	if string(res.GLB) != "glTF fake" || res.Cost != "30 credits" || res.TaskID != "task-1" {
		t.Errorf("got GLB %q cost %q task %q", res.GLB, res.Cost, res.TaskID)
	}
	if polls != 3 {
		t.Errorf("polls = %d, want 3", polls)
	}
	if !slices.Contains(*got, "45%") || (*got)[len(*got)-1] != "downloading" {
		t.Errorf("progress = %v, want 45%% and finally downloading", *got)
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

	res, err := Meshy{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Prompt: "crate"}, noProgress)
	if err == nil || !strings.Contains(err.Error(), "bad prompt") {
		t.Fatalf("expected task failure, got %v", err)
	}
	if res.TaskID != "task-1" {
		t.Errorf("TaskID = %q, want task-1", res.TaskID)
	}
}

func TestMeshyGenerateFromImage(t *testing.T) {
	fastPolling(t)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/files/model.glb":
			serveFakeGLB(w)
		case r.Method == http.MethodPost && r.URL.Path == "/openapi/v2/image-to-3d":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if url, _ := body["image_url"].(string); !strings.HasPrefix(url, "data:image/png;base64,") {
				t.Errorf("image_url = %.40q", url)
			}
			if _, ok := body["prompt"]; ok {
				t.Error("image-to-3D request must not send a prompt")
			}
			if body["ai_model"] != "meshy-7.5" || body["texture_model"] != "meshy-7" {
				t.Errorf("unexpected create body: %v", body)
			}
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"id":"task-2"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/openapi/v2/tasks/task-2":
			w.Write([]byte(`{"id":"task-2","status":"SUCCEEDED","consumed_credits":30,"output":{"model_urls":{"glb":"` +
				server.URL + `/files/model.glb"}}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	res, err := Meshy{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Image: testImage(t, 64, 64)}, noProgress)
	if err != nil {
		t.Fatal(err)
	}
	if string(res.GLB) != "glTF fake" || res.TaskID != "task-2" {
		t.Errorf("got GLB %q task %q", res.GLB, res.TaskID)
	}
}
