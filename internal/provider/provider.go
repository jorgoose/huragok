package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// Provider turns a text prompt into a GLB using one vendor's API.
type Provider interface {
	Name() string // "hunyuan" | "meshy" | "tripo" | "rodin"
	Generate(ctx context.Context, prompt string) (Result, error)
}

// Result is one vendor's finished model.
type Result struct {
	GLB  []byte
	Cost string // vendor-reported cost, e.g. "30 credits", "$0.20", "0.5 credits"; "" if the vendor reports none
}

// pollInterval is a var so tests can shorten it.
var pollInterval = 5 * time.Second

var apiClient = &http.Client{Timeout: 60 * time.Second}

// poll calls check every pollInterval until it reports done, returns an error, or ctx ends.
func poll(ctx context.Context, check func() (done bool, err error)) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			done, err := check()
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		}
	}
}

// sendJSON sends body (if non-nil) as JSON and decodes the response into out.
func sendJSON(ctx context.Context, method, url, apiKey string, body, out any) error {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encoding request: %w", err)
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return send(req, apiKey, out)
}

// send authorizes req with apiKey, sends it, and decodes a 2xx JSON response into out.
func send(req *http.Request, apiKey string, out any) error {
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := apiClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decoding response: %w", err)
	}
	return nil
}

func checkPromptLength(vendor, prompt string, max int) error {
	if n := utf8.RuneCountInString(prompt); n > max {
		return fmt.Errorf("prompt is %d characters; %s accepts at most %d", n, vendor, max)
	}
	return nil
}

func downloadResult(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating download request: %w", err)
	}

	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloading model: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading model: HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading model data: %w", err)
	}

	return data, nil
}
