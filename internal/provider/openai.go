package provider

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	openai "github.com/sashabaranov/go-openai"
)

const imageModel = "gpt-image-2.6-flare"

// promptSuffix is appended to every prompt so the concept image converts cleanly to 3D.
const promptSuffix = ", single object, centered, isolated on plain white background, product photography style, no text"

// GenerateImage calls OpenAI's image generation API and saves the result to outDir.
// Returns the path to the saved image.
func GenerateImage(ctx context.Context, apiKey, prompt, outDir string) (string, error) {
	return generateImage(ctx, openai.NewClient(apiKey), prompt, outDir)
}

func generateImage(ctx context.Context, client *openai.Client, prompt, outDir string) (string, error) {
	resp, err := client.CreateImage(ctx, openai.ImageRequest{
		Prompt:       prompt + promptSuffix,
		Model:        imageModel,
		N:            1,
		Size:         openai.CreateImageSize1024x1024,
		Quality:      openai.CreateImageQualityMedium,
		Background:   openai.CreateImageBackgroundOpaque,
		Moderation:   openai.CreateImageModerationLow,
		OutputFormat: openai.CreateImageOutputFormatPNG,
	})
	if err != nil {
		var apiErr *openai.APIError
		if errors.As(err, &apiErr) && apiErr.Code == "moderation_blocked" {
			return "", fmt.Errorf("openai blocked the prompt (moderation_blocked); rephrase it, e.g. \"sidearm prop\" instead of \"gun\"")
		}
		return "", fmt.Errorf("openai image generation: %w", err)
	}

	if len(resp.Data) == 0 {
		return "", fmt.Errorf("openai returned no images")
	}
	if resp.Data[0].B64JSON == "" {
		return "", fmt.Errorf("openai returned no image data")
	}

	data, err := base64.StdEncoding.DecodeString(resp.Data[0].B64JSON)
	if err != nil {
		return "", fmt.Errorf("decoding image: %w", err)
	}

	outPath := filepath.Join(outDir, "concept.png")
	if err := os.WriteFile(outPath, data, 0644); err != nil {
		return "", fmt.Errorf("writing image: %w", err)
	}

	return outPath, nil
}
