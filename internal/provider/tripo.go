package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
)

const tripoModel = "v3.1-20260211"

// Tripo generates models with Tripo's V3 text-to-model and image-to-model APIs.
type Tripo struct {
	APIKey, BaseURL string
}

// NewTripo returns a Tripo provider for the production API.
func NewTripo(apiKey string) Tripo {
	return Tripo{APIKey: apiKey, BaseURL: "https://openapi.tripo3d.ai/v3"}
}

func (Tripo) Name() string { return "tripo" }

func (Tripo) ModelID(bool) string { return tripoModel }

// ListPrice is the observed USD price for v3.1 with default settings (https://platform.tripo3d.ai/).
func (Tripo) ListPrice(image bool) float64 {
	if image {
		return 0.30
	}
	return 0.20
}

type tripoCreateResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		TaskID string `json:"task_id"`
	} `json:"data"`
}

type tripoUploadResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		FileToken string `json:"file_token"`
	} `json:"data"`
}

type tripoTaskResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Status       string `json:"status"`
		Progress     int    `json:"progress"` // 0-100
		ErrorCode    int    `json:"error_code"`
		ErrorMessage string `json:"error_message"`
		Output       struct {
			ModelURL string `json:"model_url"`
		} `json:"output"`
		CostAmount string `json:"cost_amount"`
	} `json:"data"`
}

// Generate creates a text-to-model or image-to-model task, waits for it, and downloads the GLB.
func (t Tripo) Generate(ctx context.Context, in Input, progress func(string)) (Result, error) {
	endpoint := "/generation/text-to-model"
	var body map[string]string
	if in.Image != nil {
		if err := checkImage("tripo", in.Image, 20<<20, 0, 0); err != nil {
			return Result{}, err
		}
		token, err := t.upload(ctx, *in.Image)
		if err != nil {
			return Result{}, fmt.Errorf("tripo: uploading image: %w", err)
		}
		endpoint = "/generation/image-to-model"
		body = map[string]string{"input": token, "model": tripoModel}
	} else {
		if err := checkPromptLength("tripo", in.Prompt, 1024); err != nil {
			return Result{}, err
		}
		body = map[string]string{"prompt": in.Prompt, "model": tripoModel}
	}

	var created tripoCreateResponse
	if err := sendJSON(ctx, http.MethodPost, t.BaseURL+endpoint, "Bearer "+t.APIKey, body, &created); err != nil {
		return Result{}, fmt.Errorf("tripo: creating task: %w", err)
	}
	if created.Code != 0 {
		return Result{}, fmt.Errorf("tripo: code %d: %s", created.Code, created.Message)
	}
	if created.Data.TaskID == "" {
		return Result{}, fmt.Errorf("tripo: no task id in response")
	}
	taskID := created.Data.TaskID

	var task tripoTaskResponse
	err := poll(ctx, func() (bool, error) {
		task = tripoTaskResponse{}
		if err := sendJSON(ctx, http.MethodGet, t.BaseURL+"/tasks/"+taskID, "Bearer "+t.APIKey, nil, &task); err != nil {
			return false, fmt.Errorf("tripo: polling task: %w", err)
		}
		if task.Code != 0 {
			return false, fmt.Errorf("tripo: code %d: %s", task.Code, task.Message)
		}
		switch d := task.Data; d.Status {
		case "success":
			if d.Output.ModelURL == "" {
				return false, fmt.Errorf("tripo: task succeeded without a model URL")
			}
			return true, nil
		case "failed", "cancelled", "banned", "expired":
			return false, fmt.Errorf("tripo: task %s: %s (code %d)", d.Status, d.ErrorMessage, d.ErrorCode)
		case "queued":
			progress("queued")
		case "running":
			progress(fmt.Sprintf("%d%%", d.Progress))
		}
		return false, nil
	})
	if err != nil {
		return Result{TaskID: taskID}, err
	}

	progress("downloading")
	data, err := downloadResult(ctx, task.Data.Output.ModelURL)
	if err != nil {
		return Result{TaskID: taskID}, fmt.Errorf("tripo: %w", err)
	}
	cost := ""
	if task.Data.CostAmount != "" {
		cost = "$" + task.Data.CostAmount
	}
	return Result{GLB: data, Cost: cost, TaskID: taskID}, nil
}

// upload sends img to Tripo's file store and returns the token that image-to-model takes as input.
// Uploads aren't billed, so transient failures are retried.
func (t Tripo) upload(ctx context.Context, img Image) (string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := writeImagePart(w, "file", img); err != nil {
		return "", fmt.Errorf("building request: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("building request: %w", err)
	}
	body := buf.Bytes()

	var resp tripoUploadResponse
	err := retry(ctx, 3, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.BaseURL+"/files", bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("creating request: %w", err)
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp = tripoUploadResponse{}
		return send(req, "Bearer "+t.APIKey, &resp)
	})
	if err != nil {
		return "", err
	}
	if resp.Code != 0 {
		return "", fmt.Errorf("code %d: %s", resp.Code, resp.Message)
	}
	if resp.Data.FileToken == "" {
		return "", errors.New("no file_token in response")
	}
	return resp.Data.FileToken, nil
}
