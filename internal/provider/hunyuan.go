package provider

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/tencentcloud/tencentcloud-sdk-go-intl-en/tencentcloud/common"
	"github.com/tencentcloud/tencentcloud-sdk-go-intl-en/tencentcloud/common/profile"
	hunyuan "github.com/tencentcloud/tencentcloud-sdk-go-intl-en/tencentcloud/hunyuan/v20230901"
)

// Hunyuan generates models with Tencent Hunyuan3D Rapid text-to-3D and image-to-3D.
type Hunyuan struct {
	SecretID, SecretKey string
}

func (Hunyuan) Name() string { return "hunyuan" }

// Generate submits the prompt or image to Hunyuan3D Rapid, waits for the job, and downloads the GLB.
func (h Hunyuan) Generate(ctx context.Context, in Input, progress func(string)) (Result, error) {
	if in.Image != nil {
		if err := checkImage("hunyuan", in.Image, 0, 128, 5000); err != nil {
			return Result{}, err
		}
		if n := base64.StdEncoding.EncodedLen(len(in.Image.Data)); n > 6<<20 {
			return Result{}, fmt.Errorf("image is %.1f MB base64-encoded; hunyuan accepts at most 6 MB", float64(n)/(1<<20))
		}
	} else if err := checkPromptLength("hunyuan", in.Prompt, 200); err != nil {
		return Result{}, err
	}

	// International endpoint, ap-singapore region.
	credential := common.NewCredential(h.SecretID, h.SecretKey)
	cpf := profile.NewClientProfile()
	cpf.HttpProfile.Endpoint = "hunyuan.intl.tencentcloudapi.com"

	client, err := hunyuan.NewClient(credential, "ap-singapore", cpf)
	if err != nil {
		return Result{}, fmt.Errorf("hunyuan: creating client: %w", err)
	}

	request := hunyuan.NewSubmitHunyuanTo3DRapidJobRequest()
	// The API rejects a prompt and an image together.
	if in.Image != nil {
		request.ImageBase64 = common.StringPtr(in.Image.Base64())
	} else {
		request.Prompt = common.StringPtr(in.Prompt)
	}
	request.ResultFormat = common.StringPtr("GLB")
	request.EnablePBR = common.BoolPtr(true)

	response, err := client.SubmitHunyuanTo3DRapidJobWithContext(ctx, request)
	if err != nil {
		return Result{}, fmt.Errorf("hunyuan: submitting job: %w", err)
	}
	if response.Response == nil || response.Response.JobId == nil || *response.Response.JobId == "" {
		return Result{}, fmt.Errorf("hunyuan: empty job ID")
	}

	jobID := *response.Response.JobId

	glbURL, err := pollForResult(ctx, client, jobID, progress)
	if err != nil {
		return Result{TaskID: jobID}, err
	}

	progress("downloading")
	data, err := downloadResult(ctx, glbURL)
	if err != nil {
		return Result{TaskID: jobID}, fmt.Errorf("hunyuan: %w", err)
	}
	return Result{GLB: data, TaskID: jobID}, nil
}

func pollForResult(ctx context.Context, client *hunyuan.Client, jobID string, progress func(string)) (string, error) {
	var glbURL string
	err := poll(ctx, func() (bool, error) {
		request := hunyuan.NewQueryHunyuanTo3DRapidJobRequest()
		request.JobId = common.StringPtr(jobID)

		resp, err := client.QueryHunyuanTo3DRapidJobWithContext(ctx, request)
		if err != nil {
			return false, fmt.Errorf("hunyuan: polling job: %w", err)
		}
		if resp.Response == nil || resp.Response.Status == nil {
			return false, nil
		}

		switch *resp.Response.Status {
		case "DONE":
			for _, f := range resp.Response.ResultFile3Ds {
				if f.Url != nil && *f.Url != "" {
					glbURL = *f.Url
					return true, nil
				}
			}
			return false, fmt.Errorf("hunyuan job finished without a model URL")
		case "FAIL":
			msg := "unknown error"
			if resp.Response.ErrorMessage != nil && *resp.Response.ErrorMessage != "" {
				msg = *resp.Response.ErrorMessage
			}
			return false, fmt.Errorf("hunyuan job failed: %s", msg)
		case "WAIT":
			progress("queued")
		case "RUN":
			progress("running")
		}
		return false, nil
	})
	return glbURL, err
}
