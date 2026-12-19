package create

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jorgoose/huragok/internal/provider"
)

func TestCappedConceptRetry(t *testing.T) {
	t.Setenv("HURAGOK_OPENAI_KEY", "")
	t.Setenv("HURAGOK_TRIPO_KEY", "test")
	dir := t.TempDir()
	calls := 0
	opts := Options{Prompt: "crate", Concept: true, Providers: []string{"tripo"}, OutDir: dir, Timeout: time.Second}
	if err := run(t.Context(), opts, []provider.Provider{failing("tripo")}, nil, fakeConcept{calls: &calls, img: pngImage(t, 8, 8)}); err == nil || calls != 1 {
		t.Fatalf("first attempt: %v, calls=%d", err, calls)
	}
	limit := 0.30
	opts.MaxCostUSD = &limit
	p, err := Prepare(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.concept != nil || p.from == nil || p.Report.Concept.Status != "reused" || p.Report.EstimatedCostUSD != 0.30 {
		t.Fatalf("retry: %+v", p.Report)
	}
	limit = 0.20
	if _, err := Prepare(opts); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("image billed at text price: %v", err)
	}
	for _, name := range []string{"concept.png", "run.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("damaged"), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := Prepare(opts); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("damaged %s: %v", name, err)
		}
	}
}
