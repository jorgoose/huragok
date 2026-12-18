package display

import (
	"fmt"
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

// mu keeps lines from concurrently finishing providers from interleaving.
var mu sync.Mutex

// Header prints the huragok banner.
func Header() {
	fmt.Println()
	fmt.Println(titleStyle.Render("  ● HURAGOK — 3D Asset Pipeline"))
	fmt.Println()
}

// Prompt prints the user's prompt.
func Prompt(prompt string) {
	fmt.Printf("  %s  %s\n\n", labelStyle.Render("Prompt:"), prompt)
}

// Started announces the providers that are about to run in parallel.
func Started(names []string) {
	fmt.Printf("  %s Generating with %s (in parallel)\n\n", labelStyle.Render("▸"), strings.Join(names, ", "))
}

// ProviderDone prints one provider's finished model.
func ProviderDone(name, path string, sizeMB float64, elapsed time.Duration, cost string) {
	details := fmt.Sprintf("%.1f MB, %s", sizeMB, elapsed.Round(100*time.Millisecond))
	if cost != "" {
		details += ", " + cost
	}
	mu.Lock()
	defer mu.Unlock()
	fmt.Printf("  %s %s  %s %s\n", successStyle.Render("✓"), name, path, dimStyle.Render("("+details+")"))
}

// ProviderFailed prints one provider's error.
func ProviderFailed(name string, err error, elapsed time.Duration) {
	mu.Lock()
	defer mu.Unlock()
	fmt.Printf("  %s %s %s\n", errorStyle.Render("✗ "+name+" "), err, dimStyle.Render(fmt.Sprintf("(%s)", elapsed.Round(100*time.Millisecond))))
}

// Summary prints how many providers produced a model and where they went.
func Summary(ok, total int, outDir string) {
	style, mark := successStyle, "✓"
	if ok == 0 {
		style, mark = errorStyle, "✗"
	}
	fmt.Printf("\n  %s %s\n\n", style.Render(fmt.Sprintf("%s %d/%d models →", mark, ok, total)), outDir)
}

// Error prints an error message.
func Error(msg string) {
	fmt.Printf("\n  %s %s\n\n", errorStyle.Render("✗ Error:"), msg)
}
