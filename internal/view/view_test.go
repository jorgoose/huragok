package view

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHandler(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{"run.json": `{"results":[]}`, "a.glb": "glTF a"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(Handler(dir))
	defer srv.Close()

	for path, want := range map[string]string{"/": string(Index), "/run.json": `{"results":[]}`, "/a.glb": "glTF a"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != want {
			t.Errorf("GET %s = %d, %d bytes", path, resp.StatusCode, len(body))
		}
	}
}

func TestServeNeedsRunJSON(t *testing.T) {
	dir := t.TempDir()
	err := Serve(context.Background(), dir, false, &bytes.Buffer{})
	if want := dir + " has no run.json"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}
