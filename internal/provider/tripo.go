package provider

import (
	"context"
	"fmt"
	"net/http"
)

const tripoModel = "v3.1-20260211"

// Tripo generates models with Tripo's V3 text-to-model API.
type Tripo struct {
	APIKey, BaseURL string
}

// NewTripo returns a Tripo provider for the production API.
func NewTripo(apiKey string) Tripo {
	return Tripo{APIKey: apiKey, BaseURL: "https://openapi.tripo3d.ai/v3"}
}

func (Tripo) Name() string { return "tripo" }

type tripoCreateResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		TaskID string `json:"task_id"`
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

// Generate creates a text-to-model task, waits for it, and downloads the GLB.
func (t Tripo) Generate(ctx context.Context, prompt string, progress func(string)) (Result, error) {
	if err := checkPromptLength("tripo", prompt, 1024); err != nil {
		return Result{}, err
	}

	var created tripoCreateResponse
	body := map[string]string{"prompt": prompt, "model": tripoModel}
	if err := sendJSON(ctx, http.MethodPost, t.BaseURL+"/generation/text-to-model", t.APIKey, body, &created); err != nil {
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
		if err := sendJSON(ctx, http.MethodGet, t.BaseURL+"/tasks/"+taskID, t.APIKey, nil, &task); err != nil {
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
