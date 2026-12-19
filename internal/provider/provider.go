package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	tcerr "github.com/tencentcloud/tencentcloud-sdk-go-intl-en/tencentcloud/common/errors"
)

// Provider turns a text prompt or an image into a GLB using one vendor's API.
type Provider interface {
	Name() string // "hunyuan" | "meshy" | "tripo" | "rodin"
	// Generate turns in.Prompt (text-to-3D) or in.Image (image-to-3D) into a GLB.
	// It calls progress with a short status ("queued", "running", "45%", "generating", "downloading")
	// whenever it learns something new. progress is never nil.
	Generate(ctx context.Context, in Input, progress func(status string)) (Result, error)
}

// ModelIDer is implemented by providers that pin a vendor model; ModelID names it for image or text input.
type ModelIDer interface {
	ModelID(image bool) string
}

// Pricer is implemented by providers with a published list price; ListPrice is in USD, 0 if unknown.
type Pricer interface {
	ListPrice(image bool) float64
}

// Result is one vendor's finished model.
type Result struct {
	GLB    []byte
	Cost   string // vendor-reported cost, e.g. "30 credits", "$0.20", "0.5 credits"; "" if the vendor reports none
	TaskID string // vendor job ID; also set when Generate fails after the job was submitted
}

// pollInterval and retryDelay are vars so tests can shorten them.
var (
	pollInterval = 5 * time.Second
	retryDelay   = 2 * time.Second
)

// maxPollErrors is how many consecutive transient errors poll tolerates.
const maxPollErrors = 5

var apiClient = &http.Client{Timeout: 60 * time.Second}

// httpStatusError is a non-2xx HTTP response.
type httpStatusError struct {
	Code int
	Body string
}

func (e *httpStatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("HTTP %d", e.Code)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Code, e.Body)
}

// isTransient reports whether err is worth retrying: rate limits, server errors and network failures.
// It is false once ctx has ended, since a client timeout can look like a context deadline.
func isTransient(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var statusErr *httpStatusError
	if errors.As(err, &statusErr) {
		return statusErr.Code == http.StatusTooManyRequests || statusErr.Code >= 500
	}
	var sdkErr *tcerr.TencentCloudSDKError
	if errors.As(err, &sdkErr) {
		return sdkErr.Code == "ClientError.NetworkError" ||
			strings.HasPrefix(sdkErr.Code, "InternalError") ||
			strings.HasPrefix(sdkErr.Code, "RequestLimitExceeded")
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// poll calls check every pollInterval until it reports done, returns a permanent error,
// returns maxPollErrors transient errors in a row, or ctx ends.
func poll(ctx context.Context, check func() (done bool, err error)) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			done, err := check()
			if err != nil {
				if !isTransient(ctx, err) {
					return err
				}
				if failures++; failures >= maxPollErrors {
					return err
				}
				continue
			}
			failures = 0
			if done {
				return nil
			}
		}
	}
}

// retry calls fn up to attempts times, waiting retryDelay between attempts, while its error is transient.
func retry(ctx context.Context, attempts int, fn func() error) error {
	for i := 1; ; i++ {
		err := fn()
		if err == nil || i >= attempts || !isTransient(ctx, err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryDelay):
		}
	}
}

// sendJSON sends body (if non-nil) as JSON and decodes the response into out.
// auth is the whole Authorization header value, e.g. "Bearer <key>"; "" sends none.
func sendJSON(ctx context.Context, method, url, auth string, body, out any) error {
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
	return send(req, auth, out)
}

// send sets Authorization to auth (unless empty), sends req, and decodes a 2xx JSON response into out (unless nil).
func send(req *http.Request, auth string, out any) error {
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := apiClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return &httpStatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	if out == nil {
		return nil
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

var downloadClient = &http.Client{Timeout: 2 * time.Minute}

// downloadResult fetches a GLB, retrying transient failures, and checks that it is one.
func downloadResult(ctx context.Context, url string) ([]byte, error) {
	var data []byte
	err := retry(ctx, 3, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return fmt.Errorf("creating download request: %w", err)
		}
		resp, err := downloadClient.Do(req)
		if err != nil {
			return fmt.Errorf("downloading model: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("downloading model: %w", &httpStatusError{Code: resp.StatusCode})
		}
		if data, err = io.ReadAll(resp.Body); err != nil {
			return fmt.Errorf("reading model data: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := checkGLB(data); err != nil {
		return nil, err
	}
	return data, nil
}

// checkGLB rejects data that lacks the binary glTF magic, such as an HTML error page.
func checkGLB(data []byte) error {
	if len(data) < 4 || string(data[:4]) != "glTF" {
		return fmt.Errorf("downloaded file is not a GLB (starts with %q)", data[:min(len(data), 16)])
	}
	return nil
}
