package display

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
)

var (
	accent  = lipgloss.Color("#5ec3ff")
	success = lipgloss.Color("#5ec3ff")
	errClr  = lipgloss.Color("#ff6659")
	dim     = lipgloss.Color("#666666")

	titleStyle   = lipgloss.NewStyle().Bold(true).Foreground(accent)
	labelStyle   = lipgloss.NewStyle().Foreground(accent)
	dimStyle     = lipgloss.NewStyle().Foreground(dim)
	successStyle = lipgloss.NewStyle().Bold(true).Foreground(success)
	errorStyle   = lipgloss.NewStyle().Bold(true).Foreground(errClr)
)

// mu keeps lines from concurrently finishing providers and the heartbeat from interleaving.
var mu sync.Mutex

// out is where every line goes; tests swap it with SetOutput.
var out io.Writer = os.Stdout

// SetOutput redirects all display output to w.
func SetOutput(w io.Writer) {
	out = w
}

// Header prints the huragok banner.
func Header() {
	fmt.Fprintln(out)
	fmt.Fprintln(out, titleStyle.Render("  ● HURAGOK — 3D Asset Pipeline"))
	fmt.Fprintln(out)
}

// Prompt prints the user's prompt.
func Prompt(prompt string) {
	fmt.Fprintf(out, "  %s  %s\n\n", labelStyle.Render("Prompt:"), prompt)
}

// ImageFile prints the --from image path.
func ImageFile(path string) {
	fmt.Fprintf(out, "  %s   %s\n\n", labelStyle.Render("Image:"), path)
}

// ConceptStarted announces the concept image request.
func ConceptStarted(model string) {
	fmt.Fprintf(out, "  %s Generating concept image with %s\n", labelStyle.Render("▸"), model)
}

// ConceptDone prints the saved concept image.
func ConceptDone(path string, sizeMB float64, elapsed time.Duration) {
	details := fmt.Sprintf("%.1f MB, %s", sizeMB, elapsed.Round(100*time.Millisecond))
	fmt.Fprintf(out, "  %s concept  %s %s\n\n", successStyle.Render("✓"), path, dimStyle.Render("("+details+")"))
}

// ConceptReused reports that an earlier concept image for the same prompt is being sent again.
func ConceptReused(path string) {
	fmt.Fprintf(out, "  %s Reusing concept image %s (delete it to generate a new one)\n\n", labelStyle.Render("▸"), path)
}

// Estimate prints the summed list price (e.g. "$1.98") of the n models that publish one.
func Estimate(usd string, n int) {
	fmt.Fprintf(out, "  %s fal list price ≈ %s for %d model(s)\n", labelStyle.Render("▸"), usd, n)
}

// Started announces the providers that are about to run in parallel; fromImage notes they get the image.
func Started(names []string, fromImage bool) {
	mode := "in parallel"
	if fromImage {
		mode += ", from the image"
	}
	fmt.Fprintf(out, "  %s Generating with %s (%s)\n\n", labelStyle.Render("▸"), strings.Join(names, ", "), mode)
}

// ProviderDone prints one provider's finished model.
func ProviderDone(name, path string, sizeMB float64, elapsed time.Duration, cost string) {
	details := fmt.Sprintf("%.1f MB, %s", sizeMB, elapsed.Round(100*time.Millisecond))
	if cost != "" {
		details += ", " + cost
	}
	mu.Lock()
	defer mu.Unlock()
	fmt.Fprintf(out, "  %s %s  %s %s\n", successStyle.Render("✓"), name, path, dimStyle.Render("("+details+")"))
}

// ProviderFailed prints one provider's error, with the vendor task ID when the job was submitted.
func ProviderFailed(name string, err error, elapsed time.Duration, taskID string) {
	details := elapsed.Round(100 * time.Millisecond).String()
	if taskID != "" {
		details += ", task " + taskID
	}
	mu.Lock()
	defer mu.Unlock()
	fmt.Fprintf(out, "  %s %s %s\n", errorStyle.Render("✗ "+name+" "), err, dimStyle.Render("("+details+")"))
}

// Heartbeat prints the status of providers still running, e.g. "meshy 45%".
func Heartbeat(elapsed time.Duration, parts []string) {
	mu.Lock()
	defer mu.Unlock()
	fmt.Fprintln(out, dimStyle.Render(fmt.Sprintf("  … %s: %s", elapsed.Round(time.Second), strings.Join(parts, ", "))))
}

// Cleared reports models deleted because out-dir held results for a different prompt or image.
func Cleared(n int, outDir string) {
	fmt.Fprintf(out, "  %s Removed %d model(s) from a previous prompt or image in %s\n", labelStyle.Render("▸"), n, outDir)
}

// Summary prints how many providers produced a model and where they went.
func Summary(ok, total int, outDir string) {
	style, mark := successStyle, "✓"
	if ok == 0 {
		style, mark = errorStyle, "✗"
	}
	fmt.Fprintf(out, "\n  %s %s\n\n", style.Render(fmt.Sprintf("%s %d/%d models →", mark, ok, total)), outDir)
}

// Error prints an error message.
func Error(msg string) {
	fmt.Fprintf(out, "\n  %s %s\n\n", errorStyle.Render("✗ Error:"), msg)
}
