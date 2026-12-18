package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPollToleratesTransientErrors(t *testing.T) {
	fastPolling(t)
	calls := 0
	err := poll(context.Background(), func() (bool, error) {
		calls++
		if calls <= 2 {
			return false, &httpStatusError{Code: 503}
		}
		return true, nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("err = %v, calls = %d; want nil, 3", err, calls)
	}
}

func TestPollGivesUpAfterMaxErrors(t *testing.T) {
	fastPolling(t)
	calls := 0
	err := poll(context.Background(), func() (bool, error) {
		calls++
		return false, &httpStatusError{Code: 503}
	})
	if err == nil || calls != maxPollErrors {
		t.Fatalf("err = %v, calls = %d; want error after %d", err, calls, maxPollErrors)
	}
}

func TestPollStopsOnPermanentError(t *testing.T) {
	fastPolling(t)
	calls := 0
	err := poll(context.Background(), func() (bool, error) {
		calls++
		return false, &httpStatusError{Code: 400, Body: "bad request"}
	})
	if err == nil || calls != 1 {
		t.Fatalf("err = %v, calls = %d; want error after 1", err, calls)
	}
}

func TestDownloadResultRetries(t *testing.T) {
	fastPolling(t)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		serveFakeGLB(w)
	}))
	defer server.Close()

	data, err := downloadResult(context.Background(), server.URL)
	if err != nil || string(data) != "glTF fake" {
		t.Fatalf("got %q, %v", data, err)
	}
	if requests != 2 {
		t.Errorf("requests = %d, want 2", requests)
	}
}

func TestDownloadResultNotGLB(t *testing.T) {
	fastPolling(t)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Write([]byte("<html>oops</html>"))
	}))
	defer server.Close()

	_, err := downloadResult(context.Background(), server.URL)
	if err == nil || !strings.Contains(err.Error(), "not a GLB") {
		t.Fatalf("expected not-a-GLB error, got %v", err)
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1", requests)
	}
}
