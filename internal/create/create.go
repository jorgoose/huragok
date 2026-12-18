package create

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jorgoose/huragok/internal/display"
	"github.com/jorgoose/huragok/internal/provider"
)

// Options configures one create run.
type Options struct {
	Prompt    string
	OutDir    string        // default "huragok-out" (set by the CLI)
	Providers []string      // empty = every provider whose keys are set
	Timeout   time.Duration // per provider; default 10m (set by the CLI)
	Concept   bool          // generate a concept image from Prompt and send that image instead of the prompt
	ImagePath string        // send this PNG/JPEG to every vendor instead of a prompt (--from)
}

// ErrInterrupted is returned when the run was cancelled (Ctrl-C) before every vendor finished.
var ErrInterrupted = errors.New("interrupted")

// heartbeatInterval is a var so tests can shorten it.
var heartbeatInterval = 30 * time.Second

// Run sends the prompt, a concept image made from it, or the --from image to every selected vendor in parallel
// and writes <vendor>.glb plus run.json to opts.OutDir. Rerunning the same prompt and image into the same
// directory merges into its run.json; a different prompt or image replaces it.
func Run(ctx context.Context, opts Options) error {
	switch {
	case opts.Concept && opts.ImagePath != "":
		return errors.New("--concept and --from can't be combined")
	case opts.ImagePath != "" && opts.Prompt != "":
		return errors.New("--from sends only the image; drop the prompt")
	case opts.ImagePath == "" && opts.Prompt == "":
		return errors.New("give a prompt, or --from <image>")
	}

	var concept conceptGenerator
	if opts.Concept {
		key := os.Getenv("HURAGOK_OPENAI_KEY")
		if key == "" {
			return errors.New("--concept needs HURAGOK_OPENAI_KEY")
		}
		concept = provider.NewOpenAIImage(key)
	}

	var from *provider.Image
	if opts.ImagePath != "" {
		data, err := os.ReadFile(opts.ImagePath)
		if err != nil {
			return fmt.Errorf("reading --from image: %w", err)
		}
		img, err := provider.LoadImage(data)
		if err != nil {
			return fmt.Errorf("--from %s: %w", opts.ImagePath, err)
		}
		from = &img
	}

	providers, err := selectProviders(opts.Providers)
	if err != nil {
		return err
	}
	return run(ctx, opts, providers, from, concept)
}

// conceptGenerator makes the concept image for --concept; tests fake it.
type conceptGenerator interface {
	Model() string
	Generate(ctx context.Context, prompt string) (provider.Image, error)
}

type registryEntry struct {
	name    string
	envVars []string
	build   func(env []string) provider.Provider
}

// registry lists every vendor in the order huragok runs and reports them.
var registry = []registryEntry{
	{"hunyuan", []string{"HURAGOK_HUNYUAN_SECRET_ID", "HURAGOK_HUNYUAN_SECRET_KEY"}, func(env []string) provider.Provider {
		return provider.Hunyuan{SecretID: env[0], SecretKey: env[1]}
	}},
	{"meshy", []string{"HURAGOK_MESHY_KEY"}, func(env []string) provider.Provider { return provider.NewMeshy(env[0]) }},
	{"tripo", []string{"HURAGOK_TRIPO_KEY"}, func(env []string) provider.Provider { return provider.NewTripo(env[0]) }},
	{"rodin", []string{"HURAGOK_RODIN_KEY"}, func(env []string) provider.Provider { return provider.NewRodin(env[0]) }},
}

// lookupEnv returns the entry's env values, or nil if any is unset.
func (e registryEntry) lookupEnv() []string {
	values := make([]string, len(e.envVars))
	for i, k := range e.envVars {
		if values[i] = os.Getenv(k); values[i] == "" {
			return nil
		}
	}
	return values
}

func selectProviders(names []string) ([]provider.Provider, error) {
	var selected []provider.Provider
	if len(names) == 0 {
		for _, e := range registry {
			if env := e.lookupEnv(); env != nil {
				selected = append(selected, e.build(env))
			}
		}
		if len(selected) == 0 {
			return nil, errors.New("no provider keys set; set at least one of HURAGOK_HUNYUAN_SECRET_ID+HURAGOK_HUNYUAN_SECRET_KEY, HURAGOK_MESHY_KEY, HURAGOK_TRIPO_KEY, HURAGOK_RODIN_KEY")
		}
		return selected, nil
	}

	seen := make(map[string]bool)
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		i := indexOfProvider(name)
		if i < 0 {
			valid := make([]string, len(registry))
			for j, e := range registry {
				valid[j] = e.name
			}
			return nil, fmt.Errorf("unknown provider %q (valid: %s)", name, strings.Join(valid, ", "))
		}
		e := registry[i]
		env := e.lookupEnv()
		if env == nil {
			return nil, fmt.Errorf("provider %s needs %s", name, strings.Join(e.envVars, " and "))
		}
		selected = append(selected, e.build(env))
	}
	return selected, nil
}

func indexOfProvider(name string) int {
	for i, e := range registry {
		if e.name == name {
			return i
		}
	}
	return -1
}

type runFile struct {
	Prompt    string       `json:"prompt,omitempty"` // absent for --from runs
	Image     *runImage    `json:"image,omitempty"`
	CreatedAt string       `json:"created_at"` // RFC 3339 UTC, start of the first run for this prompt and image in this dir
	UpdatedAt string       `json:"updated_at"` // RFC 3339 UTC, start of the latest run
	Results   []runOutcome `json:"results"`    // first-seen order
}

// runImage is the image every vendor received; absent for text-to-3D runs.
type runImage struct {
	File   string `json:"file"`            // "concept.png", "input.png" or "input.jpg", relative to out-dir
	Source string `json:"source"`          // "concept" | "file"
	Model  string `json:"model,omitempty"` // concept only, e.g. "gpt-image-2.6-flare"
	Path   string `json:"path,omitempty"`  // file only: the --from path as given
	SHA256 string `json:"sha256"`          // lowercase hex of the image bytes
}

// sameImage reports whether two runs sent the same image, or both sent none.
func sameImage(a, b *runImage) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Source == b.Source && a.SHA256 == b.SHA256
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type runOutcome struct {
	Provider  string  `json:"provider"`
	Status    string  `json:"status"`         // "ok" | "failed" | "cancelled"
	File      string  `json:"file,omitempty"` // "<name>.glb", relative to out-dir
	Seconds   float64 `json:"seconds"`        // rounded to 0.1
	Cost      string  `json:"cost,omitempty"`
	TaskID    string  `json:"task_id,omitempty"`
	Error     string  `json:"error,omitempty"`
	LastError string  `json:"last_error,omitempty"` // a later failed attempt that kept this ok model
}

// run generates with every provider. from is the --from image and concept the --concept generator;
// both nil means text-to-3D.
func run(ctx context.Context, opts Options, providers []provider.Provider, from *provider.Image, concept conceptGenerator) error {
	started := time.Now()
	if err := os.MkdirAll(opts.OutDir, 0755); err != nil {
		return fmt.Errorf("creating output directory: %w", err)
	}

	prev := loadRunFile(opts.OutDir)
	display.Header()
	if opts.Prompt != "" {
		display.Prompt(opts.Prompt)
	} else {
		display.ImageFile(opts.ImagePath)
	}

	img, ri, reused, err := resolveImage(ctx, opts, prev, from, concept)
	if err != nil {
		return err
	}

	if prev != nil && !(prev.Prompt == opts.Prompt && sameImage(prev.Image, ri)) {
		n, err := removeModels(opts.OutDir, prev.Results)
		if err != nil {
			return err
		}
		if prev.Image != nil {
			file := filepath.Base(prev.Image.File)
			if err := os.Remove(filepath.Join(opts.OutDir, file)); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("removing old image %s: %w", file, err)
			}
		}
		prev = nil
		if n > 0 {
			display.Cleared(n, opts.OutDir)
		}
	}

	if ri != nil && !reused {
		if err := writeFileAtomic(filepath.Join(opts.OutDir, ri.File), img.Data); err != nil {
			return fmt.Errorf("writing %s: %w", ri.File, err)
		}
	}

	in := provider.Input{Prompt: opts.Prompt}
	if img != nil {
		in = provider.Input{Image: img}
	}

	names := make([]string, len(providers))
	for i, p := range providers {
		names[i] = p.Name()
	}
	display.Started(names, img != nil)

	var mu sync.Mutex // guards statuses and finished
	statuses := make([]string, len(providers))
	for i := range statuses {
		statuses[i] = "starting"
	}
	finished := make([]bool, len(providers))

	stop, heartbeatDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				var parts []string
				mu.Lock()
				for i, name := range names {
					if !finished[i] {
						parts = append(parts, name+" "+statuses[i])
					}
				}
				mu.Unlock()
				if len(parts) > 0 {
					display.Heartbeat(time.Since(started), parts)
				}
			}
		}
	}()

	outcomes := make([]runOutcome, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			progress := func(s string) {
				mu.Lock()
				statuses[i] = s
				mu.Unlock()
			}
			outcomes[i] = generateOne(ctx, opts, p, in, progress)
			mu.Lock()
			finished[i] = true
			mu.Unlock()
		}()
	}
	wg.Wait()
	close(stop)
	<-heartbeatDone

	ok := 0
	for _, o := range outcomes {
		if o.Status == "ok" {
			ok++
		}
	}

	rf := runFile{
		Prompt:    opts.Prompt,
		Image:     ri,
		CreatedAt: started.UTC().Format(time.RFC3339),
		UpdatedAt: started.UTC().Format(time.RFC3339),
	}
	if prev != nil {
		if prev.CreatedAt != "" {
			rf.CreatedAt = prev.CreatedAt
		}
		rf.Results = prev.Results
	}
	rf.Results = mergeOutcomes(rf.Results, outcomes)

	data, err := json.MarshalIndent(rf, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding run.json: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(opts.OutDir, "run.json"), append(data, '\n')); err != nil {
		return fmt.Errorf("writing run.json: %w", err)
	}

	absOutDir, err := filepath.Abs(opts.OutDir)
	if err != nil {
		absOutDir = opts.OutDir
	}
	display.Summary(ok, len(providers), absOutDir)

	if ctx.Err() != nil {
		return ErrInterrupted
	}
	if ok == 0 {
		return fmt.Errorf("all %d providers failed", len(providers))
	}
	return nil
}

// resolveImage returns the image to send and its run.json entry: from as given, the previous concept image
// when prev used the same prompt and its file is intact (reused), or a newly generated concept image.
// Text runs get nils. A failed concept generation leaves out-dir untouched.
func resolveImage(ctx context.Context, opts Options, prev *runFile, from *provider.Image, concept conceptGenerator) (*provider.Image, *runImage, bool, error) {
	switch {
	case from != nil:
		return from, &runImage{File: "input" + from.Ext(), Source: "file", Path: opts.ImagePath, SHA256: sha256Hex(from.Data)}, false, nil
	case concept == nil:
		return nil, nil, false, nil
	}

	if prev != nil && prev.Prompt == opts.Prompt && prev.Image != nil && prev.Image.Source == "concept" {
		path := filepath.Join(opts.OutDir, filepath.Base(prev.Image.File))
		if data, err := os.ReadFile(path); err == nil && sha256Hex(data) == prev.Image.SHA256 {
			if img, err := provider.LoadImage(data); err == nil {
				ri := *prev.Image
				display.ConceptReused(path)
				return &img, &ri, true, nil
			}
		}
	}

	display.ConceptStarted(concept.Model())
	start := time.Now()
	img, err := concept.Generate(ctx, opts.Prompt)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, false, ErrInterrupted
		}
		return nil, nil, false, err
	}
	ri := &runImage{File: "concept.png", Source: "concept", Model: concept.Model(), SHA256: sha256Hex(img.Data)}
	display.ConceptDone(filepath.Join(opts.OutDir, ri.File), float64(len(img.Data))/(1024*1024), time.Since(start))
	return &img, ri, false, nil
}

// loadRunFile reads dir/run.json; nil if it is missing or unreadable, in which case it gets overwritten.
func loadRunFile(dir string) *runFile {
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return nil
	}
	var rf runFile
	if err := json.Unmarshal(data, &rf); err != nil {
		return nil
	}
	return &rf
}

// removeModels deletes the GLBs that results list as ok and returns how many it removed.
func removeModels(dir string, results []runOutcome) (int, error) {
	removed := 0
	for _, r := range results {
		if r.Status != "ok" || r.File == "" {
			continue
		}
		// Base keeps a crafted run.json from deleting files outside dir.
		file := filepath.Base(r.File)
		err := os.Remove(filepath.Join(dir, file))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return removed, fmt.Errorf("removing old model %s: %w", file, err)
		}
		removed++
	}
	return removed, nil
}

// mergeOutcomes folds this run's outcomes into the previous results for the same prompt.
// A vendor that failed this time keeps its earlier ok model and records the failure in LastError.
func mergeOutcomes(results, outcomes []runOutcome) []runOutcome {
	for _, o := range outcomes {
		i := slices.IndexFunc(results, func(r runOutcome) bool { return r.Provider == o.Provider })
		switch {
		case i < 0:
			results = append(results, o)
		case results[i].Status == "ok" && o.Status != "ok":
			results[i].LastError = o.Error
			if o.TaskID != "" {
				results[i].LastError += " (task " + o.TaskID + ")"
			}
		default:
			results[i] = o
		}
	}
	return results
}

// generateOne runs a single provider on in under the per-provider timeout and writes its GLB.
func generateOne(ctx context.Context, opts Options, p provider.Provider, in provider.Input, progress func(string)) runOutcome {
	name := p.Name()
	start := time.Now()
	pctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	file := name + ".glb"
	path := filepath.Join(opts.OutDir, file)
	res, err := p.Generate(pctx, in, progress)
	if err == nil {
		err = writeFileAtomic(path, res.GLB)
	}
	elapsed := time.Since(start)
	seconds := math.Round(elapsed.Seconds()*10) / 10

	if err != nil {
		status := "failed"
		switch {
		case ctx.Err() != nil:
			status, err = "cancelled", fmt.Errorf("%s: cancelled", name)
		case pctx.Err() == context.DeadlineExceeded:
			err = fmt.Errorf("%s: timed out after %s", name, opts.Timeout)
		}
		display.ProviderFailed(name, err, elapsed, res.TaskID)
		return runOutcome{Provider: name, Status: status, Seconds: seconds, TaskID: res.TaskID, Error: err.Error()}
	}

	display.ProviderDone(name, path, float64(len(res.GLB))/(1024*1024), elapsed, res.Cost)
	return runOutcome{Provider: name, Status: "ok", File: file, Seconds: seconds, Cost: res.Cost, TaskID: res.TaskID}
}

// writeFileAtomic writes data to a temp file in path's directory and renames it over path,
// so an interrupted write never leaves a truncated file behind.
func writeFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0644)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
