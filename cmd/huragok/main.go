package main

import (
	"fmt"
	"os"
	"time"

	"github.com/jorgoose/huragok/internal/create"
	"github.com/spf13/cobra"
)

func main() {
	root := &cobra.Command{
		Use:   "huragok",
		Short: "AI-powered 3D asset generation",
		Long:  "huragok wraps the workflow of going from a text description to a game-ready 3D model into a single CLI pipeline.",
		// main prints the error once; cobra would print it again.
		SilenceErrors: true,
	}

	createCmd := &cobra.Command{
		Use:   "create [prompt]",
		Short: "Generate a 3D model from a text description",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Arguments and flags parsed fine, so a failure from here on is not a usage problem.
			cmd.SilenceUsage = true
			providers, err := cmd.Flags().GetStringSlice("providers")
			if err != nil {
				return fmt.Errorf("reading --providers flag: %w", err)
			}
			outDir, err := cmd.Flags().GetString("out-dir")
			if err != nil {
				return fmt.Errorf("reading --out-dir flag: %w", err)
			}
			timeout, err := cmd.Flags().GetDuration("timeout")
			if err != nil {
				return fmt.Errorf("reading --timeout flag: %w", err)
			}
			return create.Run(cmd.Context(), create.Options{
				Prompt:    args[0],
				OutDir:    outDir,
				Providers: providers,
				Timeout:   timeout,
			})
		},
	}

	createCmd.Flags().StringSlice("providers", nil, "comma-separated vendors to run (hunyuan, meshy, tripo, rodin); default: every vendor with keys set")
	createCmd.Flags().String("out-dir", "huragok-out", "directory for <vendor>.glb files and run.json")
	createCmd.Flags().Duration("timeout", 10*time.Minute, "per-vendor time limit")

	root.AddCommand(createCmd)

	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
