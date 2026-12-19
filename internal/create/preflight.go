package create

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jorgoose/huragok/internal/provider"
)

// Attempt records the latest invocation, not the sum of earlier results kept in this directory.
type Attempt struct {
	RunID            string        `json:"run_id"`
	EstimatedCostUSD float64       `json:"estimated_cost_usd"`
	PricedModels     int           `json:"priced_models"`
	Unpriced         []string      `json:"unpriced,omitempty"`
	Concept          *conceptStage `json:"concept,omitempty"`
}

type conceptStage struct {
	Status  string  `json:"status"`
	Seconds float64 `json:"seconds"`
}

// Report keeps this invocation's results separate from the merged run.json.
type Report struct {
	Attempt
	Image   *runImage    `json:"image,omitempty"`
	Results []runOutcome `json:"results"`
	Stage   string       `json:"-"`
}

// Category distinguishes a transient failure from a permanent or mixed failure.
func (r Report) Category(err error) string {
	switch {
	case errors.Is(err, ErrInterrupted):
		return "cancelled"
	case r.Stage == "" || r.Stage == "setup":
		return "config"
	case r.Stage == "concept" && provider.IsTransient(err):
		return "network"
	case r.Stage == "models":
		for _, o := range r.Results {
			if o.Category != "network" {
				return "stage"
			}
		}
		return "network"
	}
	return "stage"
}

func estimateUSD(p provider.Provider, image bool) float64 {
	if pr, ok := p.(provider.Pricer); ok {
		return pr.ListPrice(image)
	}
	return 0
}

// preflight runs before a CLI invocation or MCP job can send anything to a provider.
func (p *Prepared) preflight() error {
	o := p.opts
	if o.OutDir == "" {
		return errors.New("give a nonempty --out-dir")
	}
	if o.Timeout <= 0 {
		return errors.New("--timeout must be positive")
	}
	r := &p.Report
	if p.concept != nil {
		// OpenAI bills tokens, not a fixed amount per concept.
		r.Unpriced = append(r.Unpriced, "OpenAI concept")
		r.Concept = &conceptStage{Status: "pending"}
	}
	for _, model := range p.providers {
		price := estimateUSD(model, p.from != nil || p.concept != nil)
		if price == 0 {
			r.Unpriced = append(r.Unpriced, model.Name())
			continue
		}
		r.EstimatedCostUSD += price
		r.PricedModels++
	}
	// The catalog's smallest price increment is one mill. Accept exact caps such as 0.20 + 0.40 = 0.60.
	r.EstimatedCostUSD = math.Round(r.EstimatedCostUSD*1000) / 1000
	if limit := o.MaxCostUSD; limit != nil {
		switch {
		case *limit < 0 || math.IsNaN(*limit) || math.IsInf(*limit, 0):
			return errors.New("--max-cost must be a finite nonnegative USD amount")
		case len(r.Unpriced) > 0:
			return fmt.Errorf("--max-cost cannot cover unknown USD prices: %s", strings.Join(r.Unpriced, ", "))
		case r.EstimatedCostUSD > *limit:
			return fmt.Errorf("estimated cost %s exceeds --max-cost $%g", provider.USD(r.EstimatedCostUSD), *limit)
		}
	}
	r.RunID = time.Now().UTC().Format("2006-01-02_150405_") + rand.Text()[:10]
	return nil
}

// checkInput keeps a directory tied to one input. Never regenerate or bill for
// a missing/tampered concept on a retry, even if no cost cap was requested.
func (p *Prepared) checkInput() error {
	o := p.opts
	if p.from != nil {
		p.Report.Image = &runImage{File: "input" + p.from.Ext(), Source: "file", Path: o.ImagePath, SHA256: sha256Hex(p.from.Data)}
	}
	data, err := os.ReadFile(filepath.Join(o.OutDir, "run.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading run.json: %w", err)
	}
	var prev runFile
	if json.Unmarshal(data, &prev) != nil || prev.Results == nil {
		return fmt.Errorf("invalid run.json in %s; choose a new --out-dir", o.OutDir)
	}
	p.prev = &prev
	if o.Concept && prev.Prompt == o.Prompt && prev.Image != nil && prev.Image.Source == "concept" {
		data, err := os.ReadFile(filepath.Join(o.OutDir, "concept.png"))
		if err != nil || sha256Hex(data) != prev.Image.SHA256 {
			return errors.New("concept.png missing or changed; restore it or choose a new --out-dir")
		}
		img, err := provider.LoadImage(data)
		if err != nil {
			return fmt.Errorf("loading saved concept.png: %w", err)
		}
		p.from, p.concept = &img, nil
		p.Report.Image = prev.Image
		p.Report.Concept = &conceptStage{Status: "reused"}
		return nil
	}
	if o.Concept || prev.Prompt != o.Prompt || !sameImage(prev.Image, p.Report.Image) {
		return fmt.Errorf("%s contains a different prompt or image; choose a new --out-dir", o.OutDir)
	}
	return nil
}
