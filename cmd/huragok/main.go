package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jorgoose/huragok/internal/create"
	"github.com/jorgoose/huragok/internal/glb"
	"github.com/jorgoose/huragok/internal/optimize"
	"github.com/jorgoose/huragok/internal/view"
	"github.com/spf13/cobra"
)

func main() {
	root := &cobra.Command{
		Use:   "huragok",
		Short: "AI-powered 3D asset generation",
		Long:  "huragok sends one prompt or image to many 3D generation models at once and gives you game-ready GLBs to compare.",
		// main prints the error once; cobra would print it again.
		SilenceErrors: true,
	}
	root.AddCommand(createCommand(), viewCommand(), modelsCommand(), optimizeCommand())

	// The first Ctrl-C cancels in-flight work so run.json still gets written; stop() then
	// restores default handling so a second Ctrl-C kills the process immediately.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
	}()

	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, create.ErrInterrupted) {
			os.Exit(130)
		}
		os.Exit(1)
	}
}

func createCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create [prompt]",
		Short: "Generate a 3D model from a text description or an image",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Arguments and flags parsed fine, so a failure from here on is not a usage problem.
			cmd.SilenceUsage = true
			f := cmd.Flags()
			providers, err := f.GetStringSlice("providers")
			if err != nil {
				return fmt.Errorf("reading --providers flag: %w", err)
			}
			outDir, err := f.GetString("out-dir")
			if err != nil {
				return fmt.Errorf("reading --out-dir flag: %w", err)
			}
			timeout, err := f.GetDuration("timeout")
			if err != nil {
				return fmt.Errorf("reading --timeout flag: %w", err)
			}
			concept, err := f.GetBool("concept")
			if err != nil {
				return fmt.Errorf("reading --concept flag: %w", err)
			}
			from, err := f.GetString("from")
			if err != nil {
				return fmt.Errorf("reading --from flag: %w", err)
			}
			opt, err := optimizeFlags(cmd)
			if err != nil {
				return err
			}
			prompt := ""
			if len(args) > 0 {
				prompt = args[0]
			}
			return create.Run(cmd.Context(), create.Options{
				Prompt:    prompt,
				OutDir:    outDir,
				Providers: providers,
				Timeout:   timeout,
				Concept:   concept,
				ImagePath: from,
				Optimize:  opt,
			})
		},
	}
	f := cmd.Flags()
	f.StringSlice("providers", nil, "comma-separated models to run (see `huragok models`), or fal:<endpoint>; default: every direct vendor with keys set, plus the default fal lineup when HURAGOK_FAL_KEY is set")
	f.String("out-dir", "huragok-out", "directory for <model>.glb files, run.json and index.html")
	f.Duration("timeout", 10*time.Minute, "per-model time limit")
	f.Bool("concept", false, "generate a concept image from the prompt with OpenAI (needs HURAGOK_OPENAI_KEY) and send that image to every model")
	f.String("from", "", "send this PNG or JPEG to every model instead of a prompt")
	addOptimizeFlags(cmd)
	return cmd
}

func addOptimizeFlags(cmd *cobra.Command) {
	cmd.Flags().Int("faces", 0, "simplify each model to at most this many triangles (needs gltfpack on PATH); the original is kept as <model>.source.glb")
	cmd.Flags().Int("max-texture", 0, "shrink each texture to at most this many pixels per side, re-encoding opaque ones as JPEG")
}

func optimizeFlags(cmd *cobra.Command) (optimize.Options, error) {
	faces, err := cmd.Flags().GetInt("faces")
	if err != nil {
		return optimize.Options{}, fmt.Errorf("reading --faces flag: %w", err)
	}
	maxTexture, err := cmd.Flags().GetInt("max-texture")
	if err != nil {
		return optimize.Options{}, fmt.Errorf("reading --max-texture flag: %w", err)
	}
	return optimize.Options{Faces: faces, MaxTexture: maxTexture}, nil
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
	cmd := &cobra.Command{
		Use:   "optimize <in.glb>",
		Short: "Make an existing GLB game-ready: fewer triangles, smaller textures",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			opt, err := optimizeFlags(cmd)
			if err != nil {
				return err
			}
			if !opt.Enabled() {
				return errors.New("give --faces and/or --max-texture")
			}
			in := args[0]
			out, err := cmd.Flags().GetString("output")
			if err != nil {
				return fmt.Errorf("reading --output flag: %w", err)
			}
			if out == "" {
				out = strings.TrimSuffix(in, filepath.Ext(in)) + ".opt.glb"
			}
			if absIn, _ := filepath.Abs(in); absIn == mustAbs(out) {
				return errors.New("--output must differ from the input; huragok never overwrites it")
			}
			data, err := os.ReadFile(in)
			if err != nil {
				return err
			}
			before, err := glb.Parse(data)
			if err != nil {
				return fmt.Errorf("%s: %w", in, err)
			}
			result, err := optimize.Run(cmd.Context(), data, opt)
			if err != nil {
				return err
			}
			after, err := glb.Parse(result)
			if err != nil {
				return err
			}
			if err := os.WriteFile(out, result, 0644); err != nil {
				return err
			}
			fmt.Printf("%s: triangles %d → %d, size %.1f MB → %.1f MB\n", out, before.Triangles(), after.Triangles(),
				float64(len(data))/(1<<20), float64(len(result))/(1<<20))
			return nil
		},
	}
	addOptimizeFlags(cmd)
	cmd.Flags().StringP("output", "o", "", "output file (default <in>.opt.glb)")
	return cmd
}

func mustAbs(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}
