package provider

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
)

// Rodin generates models with Hyper3D Rodin Gen-2.5.
type Rodin struct {
	APIKey, BaseURL string
}

// NewRodin returns a Rodin provider for the production API.
func NewRodin(apiKey string) Rodin {
	return Rodin{APIKey: apiKey, BaseURL: "https://api.hyper3d.com/api/v2"}
}

func (Rodin) Name() string { return "rodin" }

type rodinSubmitResponse struct {
	UUID string `json:"uuid"`
	Jobs struct {
		SubscriptionKey string `json:"subscription_key"`
	} `json:"jobs"`
	Consumed float64 `json:"consumed"`
	Message  string  `json:"message"`
	Error    string  `json:"error"`
}

type rodinStatusResponse struct {
	Jobs []struct {
		UUID   string `json:"uuid"`
		Status string `json:"status"`
	} `json:"jobs"`
	Error string `json:"error"`
}

type rodinDownloadResponse struct {
	List []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"list"`
	Error string `json:"error"`
}

// Generate submits a text-only Rodin task, waits for every job, and downloads the GLB.
func (r Rodin) Generate(ctx context.Context, prompt string, progress func(string)) (Result, error) {
	if err := checkPromptLength("rodin", prompt, 1024); err != nil {
		return Result{}, err
	}

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := [][2]string{
		{"prompt", prompt},
		{"tier", "Gen-2.5-Low"},
		{"mesh_mode", "Raw"},
		{"quality", "medium"},
		{"geometry_file_format", "glb"},
		{"material", "PBR"},
	}
	for _, f := range fields {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return Result{}, fmt.Errorf("rodin: building request: %w", err)
		}
	}
	if err := w.Close(); err != nil {
		return Result{}, fmt.Errorf("rodin: building request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.BaseURL+"/rodin", &buf)
	if err != nil {
		return Result{}, fmt.Errorf("rodin: creating request: %w", err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())

	// Rejections still come back as HTTP 201, with the reason in "error".
	var submitted rodinSubmitResponse
	if err := send(req, r.APIKey, &submitted); err != nil {
		return Result{}, fmt.Errorf("rodin: submitting task: %w", err)
	}
	if submitted.Error != "" {
		return Result{}, fmt.Errorf("rodin: %s: %s", submitted.Error, submitted.Message)
	}
	if submitted.UUID == "" || submitted.Jobs.SubscriptionKey == "" {
		return Result{}, fmt.Errorf("rodin: incomplete submit response")
	}
	taskID := submitted.UUID

	err = poll(ctx, func() (bool, error) {
		var status rodinStatusResponse
		body := map[string]string{"subscription_key": submitted.Jobs.SubscriptionKey}
		if err := sendJSON(ctx, http.MethodPost, r.BaseURL+"/status", r.APIKey, body, &status); err != nil {
			return false, fmt.Errorf("rodin: polling status: %w", err)
		}
		if status.Error != "" {
			return false, fmt.Errorf("rodin: %s", status.Error)
		}
		allDone := len(status.Jobs) > 0
		generating := false
		for _, job := range status.Jobs {
			if job.Status == "Failed" {
				return false, fmt.Errorf("rodin: generation failed")
			}
			if job.Status != "Done" {
				allDone = false
			}
			if job.Status == "Generating" {
				generating = true
			}
		}
		if generating {
			progress("generating")
		} else if !allDone {
			progress("queued")
		}
		return allDone, nil
	})
	if err != nil {
		return Result{TaskID: taskID}, err
	}

	// Download URLs expire quickly, so fetch the GLB right away.
	progress("downloading")
	var dl rodinDownloadResponse
	if err := sendJSON(ctx, http.MethodPost, r.BaseURL+"/download", r.APIKey, map[string]string{"task_uuid": taskID}, &dl); err != nil {
		return Result{TaskID: taskID}, fmt.Errorf("rodin: listing downloads: %w", err)
	}
	if dl.Error != "" {
		return Result{TaskID: taskID}, fmt.Errorf("rodin: %s", dl.Error)
	}
	glbURL := ""
	for _, f := range dl.List {
		if strings.HasSuffix(f.Name, ".glb") {
			glbURL = f.URL
			break
		}
	}
	if glbURL == "" {
		return Result{TaskID: taskID}, fmt.Errorf("rodin: no GLB in download list")
	}

	data, err := downloadResult(ctx, glbURL)
	if err != nil {
		return Result{TaskID: taskID}, fmt.Errorf("rodin: %w", err)
	}
	return Result{GLB: data, Cost: fmt.Sprintf("%g credits", submitted.Consumed), TaskID: taskID}, nil
}
