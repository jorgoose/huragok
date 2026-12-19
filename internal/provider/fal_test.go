package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// fakeFal plays fal's REST storage, signed upload, queue and CDN hosts on one server.
type fakeFal struct {
	t      *testing.T
	server *httptest.Server

	mu       sync.Mutex
	initiate int
	uploaded []byte
	putAuth  string
	bodies   map[string]map[string]any // endpoint → submitted body
	polls    map[string]int            // request id → status polls
	output   map[string]map[string]any // endpoint → result JSON
	failWith string                    // if set, COMPLETED carries this error
	requests int
}

func newFakeFal(t *testing.T) *fakeFal {
	f := &fakeFal{t: t, bodies: map[string]map[string]any{}, polls: map[string]int{}, output: map[string]map[string]any{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeFal) client() *Fal {
	return &Fal{APIKey: "k", QueueURL: f.server.URL + "/queue", RestURL: f.server.URL + "/rest"}
}

func (f *fakeFal) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/files/"):
		serveFakeGLB(w)
		return
	case path == "/put" && r.Method == http.MethodPut:
		f.putAuth = r.Header.Get("Authorization")
		f.uploaded, _ = io.ReadAll(r.Body)
		return
	}
	if got := r.Header.Get("Authorization"); got != "Key k" {
		f.t.Errorf("%s %s: Authorization = %q", r.Method, path, got)
	}
	switch {
	case path == "/rest/storage/upload/initiate":
		f.initiate++
		if r.URL.Query().Get("storage_type") != "fal-cdn-v3" || !strings.Contains(r.Header.Get("X-Fal-Object-Lifecycle-Preference"), "86400") {
			f.t.Errorf("initiate query %q, lifecycle %q", r.URL.RawQuery, r.Header.Get("X-Fal-Object-Lifecycle-Preference"))
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["file_name"] != "input.png" || body["content_type"] != "image/png" {
			f.t.Errorf("initiate body %v", body)
		}
		fmt.Fprintf(w, `{"upload_url":%q,"file_url":"https://cdn.example/input.png"}`, f.server.URL+"/put")
	case strings.HasPrefix(path, "/queue/") && r.Method == http.MethodPost:
		endpoint := strings.TrimPrefix(path, "/queue/")
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		f.bodies[endpoint] = body
		id := strings.ReplaceAll(endpoint, "/", "-")
		base := f.server.URL + "/requests/" + id
		fmt.Fprintf(w, `{"request_id":%q,"status_url":%q,"response_url":%q}`, id, base+"/status", base)
	case strings.HasPrefix(path, "/requests/") && strings.HasSuffix(path, "/status"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/requests/"), "/status")
		f.polls[id]++
		switch f.polls[id] {
		case 1:
			w.Write([]byte(`{"status":"IN_QUEUE","queue_position":2}`))
		case 2:
			w.Write([]byte(`{"status":"IN_PROGRESS"}`))
		default:
			if f.failWith != "" {
				fmt.Fprintf(w, `{"status":"COMPLETED","error":%q,"error_type":"content_policy_violation"}`, f.failWith)
				return
			}
			w.Write([]byte(`{"status":"COMPLETED"}`))
		}
	case strings.HasPrefix(path, "/requests/"):
		id := strings.TrimPrefix(path, "/requests/")
		for endpoint, out := range f.output {
			if strings.ReplaceAll(endpoint, "/", "-") == id {
				json.NewEncoder(w).Encode(out)
				return
			}
		}
		f.t.Errorf("no output for %s", id)
		w.WriteHeader(http.StatusNotFound)
	default:
		f.t.Errorf("unexpected request %s %s", r.Method, path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeFal) glb(endpoint, field string) {
	f.output[endpoint] = map[string]any{field: map[string]string{"url": f.server.URL + "/files/model.glb"}}
}

func falModel(t *testing.T, name string) FalModel {
	for _, m := range FalModels() {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("no fal model %s", name)
	return FalModel{}
}

func TestFalImageFlow(t *testing.T) {
	fastPolling(t)
	f := newFakeFal(t)
	f.glb("fal-ai/trellis-2", "model_glb")
	f.glb("fal-ai/hyper3d/rodin/v2.5", "model_mesh")
	client := f.client()
	img := testImage(t, 16, 16)

	var wg sync.WaitGroup
	results := make([]Result, 2)
	errs := make([]error, 2)
	progress, statuses := recordProgress()
	var pmu sync.Mutex
	for i, name := range []string{"fal-trellis2", "fal-rodin"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = client.Provider(falModel(t, name)).Generate(context.Background(), Input{Image: img},
				func(s string) { pmu.Lock(); progress(s); pmu.Unlock() })
		}()
	}
	wg.Wait()

	for i, want := range []Result{{Cost: "~$0.30", TaskID: "fal-ai-trellis-2"}, {Cost: "~$0.40", TaskID: "fal-ai-hyper3d-rodin-v2.5"}} {
		if errs[i] != nil {
			t.Fatalf("model %d: %v", i, errs[i])
		}
		if string(results[i].GLB) != "glTF fake" || results[i].Cost != want.Cost || results[i].TaskID != want.TaskID {
			t.Errorf("model %d: got GLB %q cost %q task %q", i, results[i].GLB, results[i].Cost, results[i].TaskID)
		}
	}
	if f.initiate != 1 {
		t.Errorf("image uploaded %d times, want 1", f.initiate)
	}
	if f.putAuth != "" || !bytes.Equal(f.uploaded, img.Data) {
		t.Errorf("PUT auth %q, %d bytes; want no auth and the image bytes", f.putAuth, len(f.uploaded))
	}
	wantTrellis := map[string]any{"image_url": "https://cdn.example/input.png", "resolution": float64(1024), "texture_size": float64(2048)}
	if got := f.bodies["fal-ai/trellis-2"]; !reflect.DeepEqual(got, wantTrellis) {
		t.Errorf("trellis body = %v, want %v", got, wantTrellis)
	}
	wantRodin := map[string]any{"image_urls": []any{"https://cdn.example/input.png"}, "geometry_file_format": "glb", "material": "PBR"}
	if got := f.bodies["fal-ai/hyper3d/rodin/v2.5"]; !reflect.DeepEqual(got, wantRodin) {
		t.Errorf("rodin body = %v, want %v", got, wantRodin)
	}
	for _, s := range []string{"queued", "running", "downloading"} {
		if !strings.Contains(strings.Join(*statuses, ","), s) {
			t.Errorf("progress %v lacks %s", *statuses, s)
		}
	}
}

func TestFalTextFlow(t *testing.T) {
	fastPolling(t)
	f := newFakeFal(t)
	f.glb("fal-ai/hunyuan-3d/v3.1/pro/text-to-3d", "model_glb")
	res, err := f.client().Provider(falModel(t, "fal-hunyuan")).Generate(context.Background(), Input{Prompt: "crate"}, noProgress)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.bodies["fal-ai/hunyuan-3d/v3.1/pro/text-to-3d"]; !reflect.DeepEqual(got, map[string]any{"prompt": "crate"}) {
		t.Errorf("body = %v", got)
	}
	if string(res.GLB) != "glTF fake" || res.Cost != "~$0.375" {
		t.Errorf("got GLB %q cost %q", res.GLB, res.Cost)
	}
	if f.initiate != 0 {
		t.Error("text request uploaded an image")
	}
}

func TestFalImageOnlyModelInTextMode(t *testing.T) {
	f := newFakeFal(t)
	_, err := f.client().Provider(falModel(t, "fal-trellis2")).Generate(context.Background(), Input{Prompt: "crate"}, noProgress)
	if want := "fal-trellis2 needs an image; use --from or --concept"; err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
	if f.requests != 0 {
		t.Errorf("requests = %d, want 0", f.requests)
	}
}

func TestFalCompletedWithError(t *testing.T) {
	fastPolling(t)
	f := newFakeFal(t)
	f.failWith = "content flagged"
	res, err := f.client().Provider(falModel(t, "fal-tripo")).Generate(context.Background(), Input{Prompt: "crate"}, noProgress)
	if err == nil || !strings.Contains(err.Error(), "content flagged") || !strings.Contains(err.Error(), "content_policy_violation") {
		t.Fatalf("got %v", err)
	}
	if res.TaskID != "tripo3d-h3.1-text-to-3d" {
		t.Errorf("TaskID = %q", res.TaskID)
	}
}

func TestFalGeneric(t *testing.T) {
	fastPolling(t)
	f := newFakeFal(t)
	f.glb("tripo3d/h3.1/image-to-3d", "model_mesh")
	m := GenericFalModel("tripo3d/h3.1/image-to-3d")
	res, err := f.client().Provider(m).Generate(context.Background(), Input{Image: testImage(t, 16, 16)}, noProgress)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.bodies["tripo3d/h3.1/image-to-3d"]; !reflect.DeepEqual(got, map[string]any{"image_url": "https://cdn.example/input.png"}) {
		t.Errorf("body = %v", got)
	}
	if string(res.GLB) != "glTF fake" || res.Cost != "" || m.Name != "fal:tripo3d/h3.1/image-to-3d" {
		t.Errorf("got GLB %q cost %q name %q", res.GLB, res.Cost, m.Name)
	}
}
