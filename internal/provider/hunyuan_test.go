package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDownloadResult(t *testing.T) {
	// Mock HTTP server that returns fake GLB data
	glbMagic := []byte("glTF\x02\x00\x00\x00")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "model/gltf-binary")
		w.Write(glbMagic)
	}))
	defer server.Close()

	data, err := downloadResult(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("downloadResult failed: %v", err)
	}

	if len(data) != len(glbMagic) {
		t.Errorf("expected %d bytes, got %d", len(glbMagic), len(data))
	}

	if string(data[:4]) != "glTF" {
		t.Errorf("expected glTF magic bytes, got %q", string(data[:4]))
	}
}

func TestDownloadResultHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	_, err := downloadResult(context.Background(), server.URL)
	if err == nil {
		t.Fatal("expected error for HTTP 404, got nil")
	}
}

func TestDownloadResultCancelled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("data"))
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	_, err := downloadResult(ctx, server.URL)
	if err == nil {
		t.Fatal("expected error for cancelled context, got nil")
	}
}

func TestHunyuanFakeCredentials(t *testing.T) {
	// Fails at the Tencent API call with fake credentials.
	_, err := Hunyuan{SecretID: "fake-id", SecretKey: "fake-key"}.Generate(context.Background(), Input{Prompt: "cargo crate"}, noProgress)
	if err == nil {
		t.Fatal("expected error with fake credentials, got nil")
	}
}

func TestHunyuanPromptTooLong(t *testing.T) {
	// Rejected before any client is created, so no network call happens.
	_, err := Hunyuan{SecretID: "fake-id", SecretKey: "fake-key"}.Generate(context.Background(), Input{Prompt: strings.Repeat("é", 201)}, noProgress)
	if err == nil || !strings.Contains(err.Error(), "at most 200") {
		t.Fatalf("expected prompt length error, got %v", err)
	}
}

func TestHunyuanImageTooSmall(t *testing.T) {
	// Rejected before any client is created, so no network call happens.
	_, err := Hunyuan{SecretID: "fake-id", SecretKey: "fake-key"}.Generate(context.Background(), Input{Image: testImage(t, 64, 64)}, noProgress)
	if err == nil || !strings.Contains(err.Error(), "between 128 and 5000") {
		t.Fatalf("expected image size error, got %v", err)
	}
}
