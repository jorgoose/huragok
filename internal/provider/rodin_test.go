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

func TestRodinGenerate(t *testing.T) {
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
		switch r.URL.Path {
		case "/rodin":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
			}
			f := r.MultipartForm
			if f.Value["tier"][0] != "Gen-2.5-Low" || f.Value["geometry_file_format"][0] != "glb" || f.Value["prompt"][0] != "crate" {
				t.Errorf("unexpected form: %v", f.Value)
			}
			if len(f.File["images"]) != 0 {
				t.Error("text-to-3D request must not send images")
			}
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"uuid":"u1","jobs":{"subscription_key":"sk","uuids":["j1"]},"consumed":0.5,"message":"Submitted."}`))
		case "/status":
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			if body["subscription_key"] != "sk" {
				t.Errorf("unexpected status body: %v", body)
			}
			polls++
			if polls == 1 {
				w.Write([]byte(`{"jobs":[{"uuid":"j1","status":"Generating"}]}`))
				return
			}
			w.Write([]byte(`{"jobs":[{"uuid":"j1","status":"Done"}]}`))
		case "/download":
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			if body["task_uuid"] != "u1" {
				t.Errorf("unexpected download body: %v", body)
			}
			w.Write([]byte(`{"list":[{"name":"preview.webp","url":"` + server.URL + `/files/preview.webp"},{"name":"model.glb","url":"` +
				server.URL + `/files/model.glb"}]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	progress, got := recordProgress()
	res, err := Rodin{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Prompt: "crate"}, progress)
	if err != nil {
		t.Fatal(err)
	}
	if string(res.GLB) != "glTF fake" || res.Cost != "0.5 credits" || res.TaskID != "u1" {
		t.Errorf("got GLB %q cost %q task %q", res.GLB, res.Cost, res.TaskID)
	}
	if !slices.Contains(*got, "generating") {
		t.Errorf("progress = %v, want generating", *got)
	}
	if polls != 2 {
		t.Errorf("polls = %d, want 2", polls)
	}
}

func TestRodinRejectedWith201(t *testing.T) {
	fastPolling(t)
	statusCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/status" {
			statusCalls++
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"error":"API_INSUFFICIENT_FUNDS","message":"wallet empty"}`))
	}))
	defer server.Close()

	_, err := Rodin{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Prompt: "crate"}, noProgress)
	if err == nil || !strings.Contains(err.Error(), "API_INSUFFICIENT_FUNDS") {
		t.Fatalf("expected funds error, got %v", err)
	}
	if statusCalls != 0 {
		t.Errorf("status calls = %d, want 0", statusCalls)
	}
}

func TestRodinGenerateFromImage(t *testing.T) {
	fastPolling(t)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files/model.glb":
			serveFakeGLB(w)
		case "/rodin":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatal(err)
			}
			f := r.MultipartForm
			if _, ok := f.Value["prompt"]; ok {
				t.Error("image-to-3D request must not send a prompt")
			}
			if f.Value["tier"][0] != "Gen-2.5-Low" {
				t.Errorf("unexpected form: %v", f.Value)
			}
			if imgs := f.File["images"]; len(imgs) != 1 || imgs[0].Header.Get("Content-Type") != "image/png" {
				t.Errorf("images parts = %+v, want one image/png", imgs)
			}
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"uuid":"u2","jobs":{"subscription_key":"sk","uuids":["j1"]},"consumed":0.5}`))
		case "/status":
			w.Write([]byte(`{"jobs":[{"uuid":"j1","status":"Done"}]}`))
		case "/download":
			w.Write([]byte(`{"list":[{"name":"model.glb","url":"` + server.URL + `/files/model.glb"}]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	res, err := Rodin{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), Input{Image: testImage(t, 16, 16)}, noProgress)
	if err != nil {
		t.Fatal(err)
	}
	if string(res.GLB) != "glTF fake" || res.TaskID != "u2" {
		t.Errorf("got GLB %q task %q", res.GLB, res.TaskID)
	}
}
