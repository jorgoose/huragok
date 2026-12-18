package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestOpenAIImageGenerate(t *testing.T) {
	png := testPNG(t, 16, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/images/generations" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer k" {
			t.Errorf("Authorization = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		want := map[string]any{
			"model":         "gpt-image-2.6-flare",
			"prompt":        "crate" + conceptSuffix,
			"n":             float64(1),
			"size":          "1024x1024",
			"quality":       "medium",
			"background":    "opaque",
			"moderation":    "low",
			"output_format": "png",
		}
		if !reflect.DeepEqual(body, want) {
			t.Errorf("body = %v, want %v (and no response_format)", body, want)
		}
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(png)}}})
	}))
	defer server.Close()

	img, err := OpenAIImage{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), "crate")
	if err != nil {
		t.Fatal(err)
	}
	if img.MIME != "image/png" || !bytes.Equal(img.Data, png) {
		t.Errorf("got %s, %d bytes; want image/png and the served bytes", img.MIME, len(img.Data))
	}
}

func TestOpenAIImageModerationBlocked(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"code":"moderation_blocked","message":"x"}}`))
	}))
	defer server.Close()

	_, err := OpenAIImage{APIKey: "k", BaseURL: server.URL}.Generate(context.Background(), "gun")
	if err == nil || !strings.Contains(err.Error(), "rephrase") {
		t.Fatalf("expected moderation error, got %v", err)
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1", requests)
	}
}
