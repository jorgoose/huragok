package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jorgoose/huragok/internal/create"
	"github.com/jorgoose/huragok/internal/display"
	"github.com/jorgoose/huragok/internal/mcpserver"
	"github.com/jorgoose/huragok/internal/optimize"
	"github.com/jorgoose/huragok/internal/view"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func main() {
	// The first Ctrl-C cancels in-flight work so run.json still gets written; stop() then
	// restores default handling so a second Ctrl-C kills the process immediately.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
	}()

	os.Exit(execute(ctx, os.Args[1:]))
}

type createResult struct {
	create.Report
	Output         string       `json:"output"`
	Status         string       `json:"status"`
	ElapsedSeconds float64      `json:"elapsed_seconds"`
	Error          *createError `json:"error,omitempty"`
}

type createError struct {
	Stage    string `json:"stage"`
	Category string `json:"category"`
	Message  string `json:"message"`
}

func execute(ctx context.Context, args []string) int {
	start := time.Now()
	root := &cobra.Command{
		Use:           "huragok",
		Short:         "AI-powered 3D asset generation",
		Long:          "huragok sends one prompt or image to many 3D generation models at once and gives you GLBs to compare.",
		SilenceErrors: true,
	}
	var result createResult
	generate := createCommand(&result)
	root.AddCommand(generate, viewCommand(), modelsCommand(), optimizeCommand(), mcpCommand())
	root.SetArgs(args)
	cmd, err := root.ExecuteContextC(ctx)
	code := 0
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
		if cmd == generate {
			category := result.Category(err)
			switch category {
			case "config":
				code = 2
			case "network":
				code = 3
			case "cancelled":
				code = 130
			}
			if result.Stage == "" {
				result.Stage = "setup"
			}
			result.Status = "failed"
			result.Error = &createError{result.Stage, category, err.Error()}
		} else if !cmd.SilenceUsage {
			code = 2
		}
	}
	if cmd == generate && (err != nil || result.Status != "") {
		jsonMode, _ := cmd.Flags().GetBool("json")
		// Flag parsing can fail before Cobra reaches --json.
		if err != nil && !cmd.Flags().Changed("json") {
			for _, arg := range args {
				if arg == "--" {
					break
				}
				if arg == "--json" || arg == "--json=true" {
					jsonMode = true
				}
			}
		}
		if jsonMode {
			result.ElapsedSeconds = time.Since(start).Seconds()
			if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
	}
	return code
}

func mcpCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Run huragok as an MCP server on stdin/stdout for AI agents",
		Long:  "Run huragok as an MCP server on stdin/stdout. Add it to Claude Code with: claude mcp add huragok -e HURAGOK_FAL_KEY=... -- huragok mcp",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			return mcpserver.Serve(cmd.Context(), &mcp.StdioTransport{})
		},
	}
}

func createCommand(result *createResult) *cobra.Command {
	var opts create.Options
	var jsonMode bool
	var limit float64
	cmd := &cobra.Command{
		Use:          "create [prompt]",
		SilenceUsage: true,
		Short:        "Generate a 3D model from a text description or an image",
		Args:         cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				opts.Prompt = args[0]
			}
			if cmd.Flags().Changed("max-cost") {
				opts.MaxCostUSD = &limit
			}
			if jsonMode {
				display.SetOutput(os.Stderr)
				defer display.SetOutput(os.Stdout)
			}
			opts.OutDir = result.Output
			p, err := create.Prepare(opts)
			if err != nil {
				return err
			}
			err = p.Run(cmd.Context())
			result.Report = p.Report
			result.Status = "complete"
			return err
		},
	}
	f := cmd.Flags()
	f.StringSliceVar(&opts.Providers, "providers", nil, "comma-separated models to run (see `huragok models`), or fal:<endpoint>; default: every direct vendor with keys set, plus the default fal lineup when HURAGOK_FAL_KEY is set")
	f.StringVar(&result.Output, "out-dir", "huragok-out", "directory for this input's <model>.glb files, run.json and index.html")
	f.DurationVar(&opts.Timeout, "timeout", 10*time.Minute, "per-model time limit")
	f.BoolVar(&opts.Concept, "concept", false, "generate or reuse a concept image from the prompt with OpenAI and send it to every model")
	f.StringVar(&opts.ImagePath, "from", "", "send this PNG or JPEG to every model instead of a prompt")
	f.BoolVar(&jsonMode, "json", false, "write one result object to stdout and progress to stderr")
	f.Float64Var(&limit, "max-cost", 0, "reject before submission if the estimated USD total exceeds this limit or a price is unknown")
	addOptimizeFlags(cmd, &opts.Optimize)
	return cmd
}

func addOptimizeFlags(cmd *cobra.Command, opt *optimize.Options) {
	cmd.Flags().IntVar(&opt.Faces, "faces", 0, "simplify each model to at most this many triangles (needs gltfpack on PATH); the original is kept as <model>.source.glb")
	cmd.Flags().IntVar(&opt.MaxTexture, "max-texture", 0, "shrink each texture to at most this many pixels per side, re-encoding opaque ones as JPEG")
}

func viewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "view [out-dir]",
		Short: "Compare a run's models side by side in the browser",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			noOpen, err := cmd.Flags().GetBool("no-open")
			if err != nil {
				return fmt.Errorf("reading --no-open flag: %w", err)
			}
			dir := "huragok-out"
			if len(args) > 0 {
				dir = args[0]
			}
			return view.Serve(cmd.Context(), dir, !noOpen, os.Stdout)
		},
	}
	cmd.Flags().Bool("no-open", false, "print the URL without opening a browser")
	return cmd
}

func modelsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "models",
		Short: "List the models huragok can run, their prices and the keys they need",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "MODEL\tVIA\tTEXT\tIMAGE\tDEFAULT\tPRICE\tKEYS")
			yes := func(b bool) string {
				if b {
					return "yes"
				}
				return "no"
			}
			models := create.Models()
			for _, m := range models {
				keys := m.Keys
				if m.KeysSet {
					keys += " (set)"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", m.Name, m.Via, yes(m.Text), yes(m.Image), yes(m.Default), m.Price, keys)
			}
			if err := w.Flush(); err != nil {
				return err
			}
			fmt.Println("\nfal prices are list prices from fal.ai on 2026-12-18. Any other fal model that takes image_url or prompt")
			fmt.Println("and returns model_glb or model_mesh runs as --providers fal:<endpoint>, e.g. fal:tripo3d/h3.1/image-to-3d.")

			fmt.Println("\nGet keys:")
			links := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			seen := make(map[string]bool)
			hasAffiliate := false
			for _, m := range models {
				if seen[m.Keys] {
					continue
				}
				seen[m.Keys] = true
				url := m.SignupURL
				if m.Affiliate {
					url += " (affiliate link)"
					hasAffiliate = true
				}
				fmt.Fprintf(links, "  %s\t%s\n", m.Keys, url)
			}
			if err := links.Flush(); err != nil {
				return err
			}
			if hasAffiliate {
				fmt.Println("Affiliate links pay huragok's author a commission if you subscribe through them; your price is the same.")
			}
			return nil
		},
	}
}

func optimizeCommand() *cobra.Command {
	var opt optimize.Options
	cmd := &cobra.Command{
		Use:   "optimize <in.glb>",
		Short: "Reduce triangle counts and texture sizes in an existing GLB",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			if !opt.Enabled() {
				return errors.New("give --faces and/or --max-texture")
			}
			out, err := cmd.Flags().GetString("output")
			if err != nil {
				return fmt.Errorf("reading --output flag: %w", err)
			}
			result, err := optimize.File(cmd.Context(), args[0], out, opt)
			if err != nil {
				return err
			}
			fmt.Printf("%s: triangles %d → %d, size %.1f MB → %.1f MB\n", result.Output, result.TrianglesBefore, result.TrianglesAfter,
				float64(result.BytesBefore)/(1<<20), float64(result.BytesAfter)/(1<<20))
			return nil
		},
	}
	addOptimizeFlags(cmd, &opt)
	cmd.Flags().StringP("output", "o", "", "output file (default <in>.opt.glb)")
	return cmd
}
