package create

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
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
}

// Run sends the prompt to every selected vendor in parallel and writes <vendor>.glb plus run.json to opts.OutDir.
func Run(ctx context.Context, opts Options) error {
	providers, err := selectProviders(opts.Providers)
	if err != nil {
		return err
	}
	return run(ctx, opts, providers)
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
	Prompt    string       `json:"prompt"`
	CreatedAt string       `json:"created_at"` // RFC 3339 UTC, time when run started
	Results   []runOutcome `json:"results"`    // provider order
}

type runOutcome struct {
	Provider string  `json:"provider"`
	Status   string  `json:"status"`         // "ok" | "failed"
	File     string  `json:"file,omitempty"` // "<name>.glb", relative to out-dir
	Seconds  float64 `json:"seconds"`        // rounded to 0.1
	Cost     string  `json:"cost,omitempty"`
	Error    string  `json:"error,omitempty"`
}

func run(ctx context.Context, opts Options, providers []provider.Provider) error {
	started := time.Now()
	if err := os.MkdirAll(opts.OutDir, 0755); err != nil {
		return fmt.Errorf("creating output directory: %w", err)
	}

	names := make([]string, len(providers))
	for i, p := range providers {
		names[i] = p.Name()
	}
	display.Header()
	display.Prompt(opts.Prompt)
	display.Started(names)

	outcomes := make([]runOutcome, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outcomes[i] = generateOne(ctx, opts, p)
		}()
	}
	wg.Wait()

	ok := 0
	for _, o := range outcomes {
		if o.Status == "ok" {
			ok++
		}
	}

	data, err := json.MarshalIndent(runFile{
		Prompt:    opts.Prompt,
		CreatedAt: started.UTC().Format(time.RFC3339),
		Results:   outcomes,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding run.json: %w", err)
	}
	if err := os.WriteFile(filepath.Join(opts.OutDir, "run.json"), append(data, '\n'), 0644); err != nil {
		return fmt.Errorf("writing run.json: %w", err)
	}

	absOutDir, err := filepath.Abs(opts.OutDir)
	if err != nil {
		absOutDir = opts.OutDir
	}
	display.Summary(ok, len(providers), absOutDir)

	if ok == 0 {
		return fmt.Errorf("all %d providers failed", len(providers))
	}
	return nil
}

// generateOne runs a single provider under the per-provider timeout and writes its GLB.
func generateOne(ctx context.Context, opts Options, p provider.Provider) runOutcome {
	name := p.Name()
	start := time.Now()
	pctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	file := name + ".glb"
	path := filepath.Join(opts.OutDir, file)
	res, err := p.Generate(pctx, opts.Prompt)
	if err == nil {
		err = os.WriteFile(path, res.GLB, 0644)
	}
	elapsed := time.Since(start)
	seconds := math.Round(elapsed.Seconds()*10) / 10

	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("%s: timed out after %s", name, opts.Timeout)
		}
		display.ProviderFailed(name, err, elapsed)
		return runOutcome{Provider: name, Status: "failed", Seconds: seconds, Error: err.Error()}
	}

	display.ProviderDone(name, path, float64(len(res.GLB))/(1024*1024), elapsed, res.Cost)
	return runOutcome{Provider: name, Status: "ok", File: file, Seconds: seconds, Cost: res.Cost}
}
