package provider

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const conceptModel = "gpt-image-2.6-flare"

// conceptSuffix steers the image toward a single clean object that image-to-3D models reconstruct well.
const conceptSuffix = ", single object, centered, isolated on plain white background, product photography style, no text"

// OpenAIImage generates concept images with OpenAI's image API.
type OpenAIImage struct{ APIKey, BaseURL string }

// NewOpenAIImage returns a generator for the production API.
func NewOpenAIImage(apiKey string) OpenAIImage {
	return OpenAIImage{APIKey: apiKey, BaseURL: "https://api.openai.com/v1"}
}

func (OpenAIImage) Model() string { return conceptModel }

// Generate returns one 1024x1024 PNG for prompt. It is never retried: OpenAI bills every image it renders.
func (o OpenAIImage) Generate(ctx context.Context, prompt string) (Image, error) {
	// GPT Image models reject response_format, so it is never sent.
	body := map[string]any{
		"model":         conceptModel,
		"prompt":        prompt + conceptSuffix,
		"n":             1,
		"size":          "1024x1024",
		"quality":       "medium",
		"background":    "opaque",
		"moderation":    "low",
		"output_format": "png",
	}
	var resp struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := sendJSON(ctx, http.MethodPost, o.BaseURL+"/images/generations", "Bearer "+o.APIKey, body, &resp); err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.Code == http.StatusBadRequest && strings.Contains(statusErr.Body, "moderation_blocked") {
			return Image{}, errors.New(`openai blocked the prompt (moderation_blocked); rephrase it, e.g. "sidearm prop" instead of "gun"`)
		}
		return Image{}, fmt.Errorf("openai: generating concept image: %w", err)
	}
	if len(resp.Data) == 0 || resp.Data[0].B64JSON == "" {
		return Image{}, errors.New("openai: response has no image")
	}
	data, err := base64.StdEncoding.DecodeString(resp.Data[0].B64JSON)
	if err != nil {
		return Image{}, fmt.Errorf("openai: decoding image: %w", err)
	}
	img, err := LoadImage(data)
	if err != nil {
		return Image{}, fmt.Errorf("openai: %w", err)
	}
	return img, nil
}
