package provider

import (
	"context"
	"fmt"
	"net/http"
)

// Meshy generates models with Meshy's text-to-3D and image-to-3D APIs.
type Meshy struct {
	APIKey, BaseURL string
}

// NewMeshy returns a Meshy provider for the production API.
func NewMeshy(apiKey string) Meshy {
	return Meshy{APIKey: apiKey, BaseURL: "https://api.meshy.ai"}
}

func (Meshy) Name() string { return "meshy" }

func (Meshy) ModelID(bool) string { return "meshy-7.5" }

type meshyTask struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Progress  int    `json:"progress"` // 0-100
	TaskError struct {
		Message string `json:"message"`
	} `json:"task_error"`
	ConsumedCredits int `json:"consumed_credits"`
	Output          struct {
		ModelURLs struct {
			GLB string `json:"glb"`
		} `json:"model_urls"`
	} `json:"output"`
}

// Generate creates a textured text-to-3D or image-to-3D task, waits for it, and downloads the GLB.
func (m Meshy) Generate(ctx context.Context, in Input, progress func(string)) (Result, error) {
	body := map[string]any{
		"ai_model":       "meshy-7.5",
		"should_texture": true,
		"texture_model":  "meshy-7",
		"target_formats": []string{"glb"},
	}
	endpoint := "/openapi/v2/text-to-3d"
	if in.Image != nil {
		if err := checkImage("meshy", in.Image, 20<<20, 32, 0); err != nil {
			return Result{}, err
		}
		body["image_url"] = in.Image.DataURI()
		endpoint = "/openapi/v2/image-to-3d"
	} else {
		if err := checkPromptLength("meshy", in.Prompt, 800); err != nil {
			return Result{}, err
		}
		body["prompt"] = in.Prompt
	}

	var created meshyTask
	if err := sendJSON(ctx, http.MethodPost, m.BaseURL+endpoint, "Bearer "+m.APIKey, body, &created); err != nil {
		return Result{}, fmt.Errorf("meshy: creating task: %w", err)
	}
	if created.ID == "" {
		return Result{}, fmt.Errorf("meshy: no task id in response")
	}
	taskID := created.ID

	var task meshyTask
	err := poll(ctx, func() (bool, error) {
		task = meshyTask{}
		if err := sendJSON(ctx, http.MethodGet, m.BaseURL+"/openapi/v2/tasks/"+created.ID, "Bearer "+m.APIKey, nil, &task); err != nil {
			return false, fmt.Errorf("meshy: polling task: %w", err)
		}
		switch task.Status {
		case "SUCCEEDED":
			if task.Output.ModelURLs.GLB == "" {
				return false, fmt.Errorf("meshy: task succeeded without a GLB URL")
			}
			return true, nil
		case "FAILED", "CANCELED":
			return false, fmt.Errorf("meshy: task %s: %s", task.Status, task.TaskError.Message)
		case "PENDING":
			progress("queued")
		case "IN_PROGRESS":
			progress(fmt.Sprintf("%d%%", task.Progress))
		}
		return false, nil
	})
	if err != nil {
		return Result{TaskID: taskID}, err
	}

	progress("downloading")
	data, err := downloadResult(ctx, task.Output.ModelURLs.GLB)
	if err != nil {
		return Result{TaskID: taskID}, fmt.Errorf("meshy: %w", err)
	}
	return Result{GLB: data, Cost: fmt.Sprintf("%d credits", task.ConsumedCredits), TaskID: taskID}, nil
}
