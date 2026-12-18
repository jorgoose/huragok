package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
)

func testClient(serverURL string) *openai.Client {
	cfg := openai.DefaultConfig("test")
	cfg.BaseURL = serverURL + "/v1"
	return openai.NewClientWithConfig(cfg)
}

func TestGenerateImageRequestAndSave(t *testing.T) {
	png := []byte("\x89PNG fake")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/images/generations" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding request body: %v", err)
		}
		if body["model"] != "gpt-image-2.6-flare" {
			t.Errorf("model = %v, want gpt-image-2.6-flare", body["model"])
		}
		if body["prompt"] != "cargo crate"+promptSuffix {
			t.Errorf("prompt = %v", body["prompt"])
		}
		if body["size"] != "1024x1024" {
			t.Errorf("size = %v, want 1024x1024", body["size"])
		}
		if _, ok := body["response_format"]; ok {
			t.Error("response_format must not be sent to GPT Image models")
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(png)}},
		})
	}))
	defer server.Close()

	path, err := generateImage(context.Background(), testClient(server.URL), "cargo crate", t.TempDir())
	if err != nil {
		t.Fatalf("generateImage failed: %v", err)
	}
	if !strings.HasSuffix(path, "concept.png") {
		t.Errorf("path = %q, want suffix concept.png", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(png) {
		t.Errorf("saved bytes = %q, want %q", got, png)
	}
}

func TestGenerateImageModerationBlocked(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"type":"image_generation_user_error","code":"moderation_blocked","message":"blocked"}}`))
	}))
	defer server.Close()

	_, err := generateImage(context.Background(), testClient(server.URL), "gun", t.TempDir())
	if err == nil {
		t.Fatal("expected error for moderation_blocked, got nil")
	}
	if !strings.Contains(err.Error(), "rephrase") {
		t.Errorf("error %q should ask to rephrase", err)
	}
	if requests != 1 {
		t.Errorf("server saw %d requests, want 1 (no retry)", requests)
	}
}
