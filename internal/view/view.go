// Package view serves an out-dir's comparison page: every model side by side in <model-viewer>.
package view

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Index is the comparison page. It reads run.json next to it, so it never needs regenerating.
//
//go:embed index.html
var Index []byte

// Handler serves Index at / and the files in dir otherwise. Serving Index from memory lets out-dirs
// from older huragok versions, which have no index.html, open too.
func Handler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(Index)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// Serve serves dir on a random localhost port until ctx ends, printing the URL to out and opening it
// in the default browser when open is set. Chrome blocks GLB and JSON loads from file:// pages, which
// is why the page needs a server.
func Serve(ctx context.Context, dir string, open bool, out io.Writer) error {
	s, err := Listen(dir)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Viewing %s at %s (Ctrl-C to stop)\n", dir, s.URL)
	if open {
		if err := OpenBrowser(s.URL); err != nil {
			fmt.Fprintf(out, "Couldn't open a browser (%v); open the URL yourself.\n", err)
		}
	}
	return s.Serve(ctx)
}

// Server serves one out-dir's comparison page on a random localhost port.
type Server struct {
	URL string
	ln  net.Listener
	srv *http.Server
}

// Listen checks dir has run.json and starts listening. Call Serve to handle requests.
func Listen(dir string) (*Server, error) {
	if _, err := os.Stat(filepath.Join(dir, "run.json")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s has no run.json", dir)
		}
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return &Server{
		URL: "http://" + ln.Addr().String() + "/",
		ln:  ln,
		srv: &http.Server{Handler: Handler(dir), ReadHeaderTimeout: 10 * time.Second},
	}, nil
}

// Serve handles requests until ctx ends.
func (s *Server) Serve(ctx context.Context) error {
	errc := make(chan error, 1)
	go func() { errc <- s.srv.Serve(s.ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return s.srv.Shutdown(shutdown)
	}
}

// OpenBrowser starts the default browser at url.
func OpenBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
