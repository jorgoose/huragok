package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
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
	res, err := Tripo{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Prompt: "crate"}, progress)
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

	_, err := Tripo{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Prompt: "crate"}, noProgress)
	if err == nil || !strings.Contains(err.Error(), "insufficient balance") {
		t.Fatalf("expected balance error, got %v", err)
	}
	if polls != 0 {
		t.Errorf("polls = %d, want 0", polls)
	}
}

func TestTripoGenerateFromImage(t *testing.T) {
	fastPolling(t)
	img := testImage(t, 16, 16)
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
		case r.Method == http.MethodPost && r.URL.Path == "/files":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatal(err)
			}
			files := r.MultipartForm.File["file"]
			if len(files) != 1 {
				t.Fatalf("file parts = %d, want 1", len(files))
			}
			if ct := files[0].Header.Get("Content-Type"); ct != "image/png" {
				t.Errorf("file Content-Type = %q", ct)
			}
			f, err := files[0].Open()
			if err != nil {
				t.Fatal(err)
			}
			data, _ := io.ReadAll(f)
			f.Close()
			if !bytes.Equal(data, img.Data) {
				t.Error("uploaded bytes differ from the input image")
			}
			w.Write([]byte(`{"code":0,"data":{"file_token":"file_x"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/generation/image-to-model":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if want := map[string]string{"input": "file_x", "model": "v3.1-20260211"}; !reflect.DeepEqual(body, want) {
				t.Errorf("create body = %v, want %v", body, want)
			}
			w.Write([]byte(`{"code":0,"data":{"task_id":"t2"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/tasks/t2":
			w.Write([]byte(`{"code":0,"data":{"status":"success","progress":100,"cost_amount":"0.30","output":{"model_url":"` +
				server.URL + `/files/model.glb"}}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	res, err := Tripo{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Image: img}, noProgress)
	if err != nil {
		t.Fatal(err)
	}
	if string(res.GLB) != "glTF fake" || res.Cost != "$0.30" || res.TaskID != "t2" {
		t.Errorf("got GLB %q cost %q task %q", res.GLB, res.Cost, res.TaskID)
	}
}

func TestTripoUploadError(t *testing.T) {
	fastPolling(t)
	generations := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/generation/") {
			generations++
		}
		w.Write([]byte(`{"code":1004,"message":"bad file"}`))
	}))
	defer server.Close()

	_, err := Tripo{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Image: testImage(t, 16, 16)}, noProgress)
	if err == nil || !strings.Contains(err.Error(), "uploading image") || !strings.Contains(err.Error(), "bad file") {
		t.Fatalf("expected upload error, got %v", err)
	}
	if generations != 0 {
		t.Errorf("generation requests = %d, want 0", generations)
	}
}
