package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
)

// FalModel is one model on fal.ai: its text and image endpoints and how to talk to them.
type FalModel struct {
	Name          string         // "fal-trellis2", or "fal:<endpoint>" for the generic form
	Family        string         // vendor family it shares with a direct provider ("tripo", ...), or ""
	Default       bool           // part of the lineup run when no --providers are given
	ImageEndpoint string         // "" if the model has no image-to-3D endpoint
	TextEndpoint  string         // "" if the model has no text-to-3D endpoint
	ImageField    string         // "image_url", "input_image_url", or "image_urls" (sent as a one-element list)
	GLBFields     []string       // response fields tried in order for the GLB, e.g. {"model_glb", "model_mesh"}
	Params        map[string]any // fixed extra input
	ImagePrice    float64        // list price in USD; 0 = unknown
	TextPrice     float64
}

// Endpoint returns the model's endpoint for image or text input, "" if it has none.
func (m FalModel) Endpoint(image bool) string {
	if image {
		return m.ImageEndpoint
	}
	return m.TextEndpoint
}

// USD formats a price with cents, or tenths of a cent when it has them: $0.30, $0.375.
func USD(p float64) string {
	if s := fmt.Sprintf("%.2f", p); math.Abs(p*100-math.Round(p*100)) < 1e-9 {
		return "$" + s
	}
	return fmt.Sprintf("$%.3f", p)
}

// Price returns the list price for image or text input; 0 = unknown.
func (m FalModel) Price(image bool) float64 {
	if image {
		return m.ImagePrice
	}
	return m.TextPrice
}

// FalModels returns the curated fal models. List prices are from each model's fal page on 2026-12-18.
func FalModels() []FalModel {
	return []FalModel{
		{Name: "fal-trellis2", Default: true, ImageEndpoint: "fal-ai/trellis-2", ImageField: "image_url",
			GLBFields: []string{"model_glb"}, Params: map[string]any{"resolution": 1024, "texture_size": 2048}, ImagePrice: 0.30},
		{Name: "fal-seed3d", Default: true, ImageEndpoint: "bytedance/seed3d/v3", ImageField: "image_url",
			GLBFields: []string{"model_mesh"}, Params: map[string]any{"output_format": "glb"}, ImagePrice: 0.50},
		{Name: "fal-tripo", Family: "tripo", Default: true, ImageEndpoint: "tripo3d/h3.5/image-to-3d", TextEndpoint: "tripo3d/h3.1/text-to-3d",
			ImageField: "image_url", GLBFields: []string{"model_mesh"}, ImagePrice: 0.40, TextPrice: 0.20},
		{Name: "fal-rodin", Family: "rodin", Default: true, ImageEndpoint: "fal-ai/hyper3d/rodin/v2.5", TextEndpoint: "fal-ai/hyper3d/rodin/v2.5/text-to-3d",
			ImageField: "image_urls", GLBFields: []string{"model_mesh"}, Params: map[string]any{"geometry_file_format": "glb", "material": "PBR"},
			ImagePrice: 0.40, TextPrice: 0.40},
		{Name: "fal-hunyuan", Family: "hunyuan", Default: true, ImageEndpoint: "fal-ai/hunyuan-3d/v3.1/pro/image-to-3d",
			TextEndpoint: "fal-ai/hunyuan-3d/v3.1/pro/text-to-3d", ImageField: "input_image_url", GLBFields: []string{"model_glb"},
			ImagePrice: 0.375, TextPrice: 0.375},
		{Name: "fal-meshy", Family: "meshy", ImageEndpoint: "meshy/v7.5/image-to-3d", TextEndpoint: "meshy/v7.5/text-to-3d",
			ImageField: "image_url", GLBFields: []string{"model_glb"}, Params: map[string]any{"should_texture": true, "texture_resolution": "2k"},
			ImagePrice: 1.20, TextPrice: 1.20},
	}
}

// GenericFalModel runs any fal endpoint that takes "image_url" or "prompt" and returns "model_glb" or "model_mesh".
func GenericFalModel(endpoint string) FalModel {
	return FalModel{Name: "fal:" + endpoint, ImageEndpoint: endpoint, TextEndpoint: endpoint,
		ImageField: "image_url", GLBFields: []string{"model_glb", "model_mesh"}}
}

// Fal calls fal.ai's queue API. One Fal is shared by every fal model in a run, so each image is uploaded once.
type Fal struct {
	APIKey, QueueURL, RestURL string

	mu      sync.Mutex
	uploads map[[32]byte]*falUpload
}

type falUpload struct {
	once sync.Once
	url  string
	err  error
}

// NewFal returns a client for the production API.
func NewFal(apiKey string) *Fal {
	return &Fal{APIKey: apiKey, QueueURL: "https://queue.fal.run", RestURL: "https://rest.fal.ai"}
}

// Provider returns a Provider that runs m through f.
func (f *Fal) Provider(m FalModel) Provider { return falProvider{f, m} }

type falProvider struct {
	fal *Fal
	m   FalModel
}

func (p falProvider) Name() string { return p.m.Name }

// ModelID returns the fal endpoint used for image or text input.
func (p falProvider) ModelID(image bool) string { return p.m.Endpoint(image) }

// ListPrice returns the model's fal list price for image or text input.
func (p falProvider) ListPrice(image bool) float64 { return p.m.Price(image) }

type falSubmitResponse struct {
	RequestID   string `json:"request_id"`
	StatusURL   string `json:"status_url"`
	ResponseURL string `json:"response_url"`
}

type falStatusResponse struct {
	Status    string `json:"status"`
	Error     string `json:"error"`
	ErrorType string `json:"error_type"`
}

// Generate uploads the image if there is one, submits the request to fal's queue, waits for it, and downloads the GLB.
func (p falProvider) Generate(ctx context.Context, in Input, progress func(string)) (Result, error) {
	name, image := p.m.Name, in.Image != nil
	endpoint := p.m.Endpoint(image)
	switch {
	case endpoint == "" && image:
		return Result{}, fmt.Errorf("%s needs a prompt", name)
	case endpoint == "":
		return Result{}, fmt.Errorf("%s needs an image; use --from or --concept", name)
	}

	body := make(map[string]any, len(p.m.Params)+1)
	for k, v := range p.m.Params {
		body[k] = v
	}
	if image {
		url, err := p.fal.upload(ctx, *in.Image)
		if err != nil {
			return Result{}, fmt.Errorf("fal: uploading image: %w", err)
		}
		if p.m.ImageField == "image_urls" {
			body["image_urls"] = []string{url}
		} else {
			body[p.m.ImageField] = url
		}
	} else {
		body["prompt"] = in.Prompt
	}

	auth := "Key " + p.fal.APIKey
	var submitted falSubmitResponse
	if err := sendJSON(ctx, http.MethodPost, p.fal.QueueURL+"/"+endpoint, auth, body, &submitted); err != nil {
		return Result{}, fmt.Errorf("%s: submitting request: %w", name, err)
	}
	if submitted.RequestID == "" || submitted.StatusURL == "" || submitted.ResponseURL == "" {
		return Result{}, fmt.Errorf("%s: incomplete submit response", name)
	}
	taskID := submitted.RequestID

	err := poll(ctx, func() (bool, error) {
		var st falStatusResponse
		if err := sendJSON(ctx, http.MethodGet, submitted.StatusURL, auth, nil, &st); err != nil {
			return false, fmt.Errorf("%s: polling status: %w", name, err)
		}
		switch st.Status {
		case "COMPLETED":
			if st.Error != "" {
				return false, fmt.Errorf("%s: %s (%s)", name, st.Error, st.ErrorType)
			}
			return true, nil
		case "IN_QUEUE":
			progress("queued")
		case "IN_PROGRESS":
			progress("running")
		}
		return false, nil
	})
	if err != nil {
		return Result{TaskID: taskID}, err
	}

	var out map[string]any
	if err := sendJSON(ctx, http.MethodGet, submitted.ResponseURL, auth, nil, &out); err != nil {
		return Result{TaskID: taskID}, fmt.Errorf("%s: fetching result: %w", name, err)
	}
	glbURL := ""
	for _, field := range p.m.GLBFields {
		if file, ok := out[field].(map[string]any); ok {
			if u, _ := file["url"].(string); u != "" {
				glbURL = u
				break
			}
		}
	}
	if glbURL == "" {
		return Result{TaskID: taskID}, fmt.Errorf("%s: response has no GLB (fields tried: %s)", name, strings.Join(p.m.GLBFields, ", "))
	}

	progress("downloading")
	data, err := downloadResult(ctx, glbURL)
	if err != nil {
		return Result{TaskID: taskID}, fmt.Errorf("%s: %w", name, err)
	}
	cost := ""
	if price := p.m.Price(image); price > 0 {
		cost = "~" + USD(price)
	}
	return Result{GLB: data, Cost: cost, TaskID: taskID}, nil
}

// upload puts img on fal's CDN once per run and returns its URL; concurrent callers share the upload.
func (f *Fal) upload(ctx context.Context, img Image) (string, error) {
	f.mu.Lock()
	if f.uploads == nil {
		f.uploads = make(map[[32]byte]*falUpload)
	}
	key := sha256.Sum256(img.Data)
	u, ok := f.uploads[key]
	if !ok {
		u = &falUpload{}
		f.uploads[key] = u
	}
	f.mu.Unlock()

	u.once.Do(func() { u.url, u.err = f.uploadOnce(ctx, img) })
	return u.url, u.err
}

// uploadOnce initiates a CDN upload (expiring after a day), then PUTs the bytes to the signed URL.
// Uploads aren't billed, so transient failures are retried.
func (f *Fal) uploadOnce(ctx context.Context, img Image) (string, error) {
	initBody, err := json.Marshal(map[string]string{"file_name": "input" + img.Ext(), "content_type": img.MIME})
	if err != nil {
		return "", err
	}
	var initiated struct {
		UploadURL string `json:"upload_url"`
		FileURL   string `json:"file_url"`
	}
	err = retry(ctx, 3, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			f.RestURL+"/storage/upload/initiate?storage_type=fal-cdn-v3", bytes.NewReader(initBody))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		// The storage API takes X-Fal-Object-Lifecycle; "-Preference" is the queue API's header.
		req.Header.Set("X-Fal-Object-Lifecycle", `{"expiration_duration_seconds": 86400}`)
		return send(req, "Key "+f.APIKey, &initiated)
	})
	if err != nil {
		return "", fmt.Errorf("initiating: %w", err)
	}
	if initiated.UploadURL == "" || initiated.FileURL == "" {
		return "", errors.New("initiate response lacks upload_url or file_url")
	}

	err = retry(ctx, 3, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, initiated.UploadURL, bytes.NewReader(img.Data))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", img.MIME)
		return send(req, "", nil) // the signed URL carries its own authorization
	})
	if err != nil {
		return "", fmt.Errorf("uploading bytes: %w", err)
	}
	return initiated.FileURL, nil
}
