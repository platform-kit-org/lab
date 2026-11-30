package main

import (
	"fmt"

	"github.com/GSI-HPC/go-clikit/cobratree"
	"github.com/spf13/cobra"

	"github.com/platform-kit-org/lab/reach"
	metal "github.com/platform-kit-org/lab/scenarios/metal"
)

// reachCmd checks that this workstation reaches what the lab of metal needs
// outside it: what the workstation downloads, and what the Talos machines
// reach through its NAT (their DNS and NTP servers, the registries, the
// discovery service). The verb doctor of the lab script runs it.
func reachCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reach --spec <lab.yaml>",
		Short: "check that the workstation reaches what the lab needs from the network",
		Long: "The table of the endpoints goes to stderr. The number of endpoints that the lab needs\n" +
			"and does not reach goes to stdout.",
		Args: cobra.NoArgs,
	}
	fs := cmd.Flags()
	specPath := fs.String("spec", "", "the lab file (lab.yaml)")
	timeout := fs.Duration("timeout", reach.ProbeTimeout, "how long each check waits for an answer")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if *specPath == "" {
			return cobratree.Usagef("--spec is required")
		}
		s, err := metal.Load(*specPath)
		if err != nil {
			return err
		}
		probes, err := s.Probes()
		if err != nil {
			return fmt.Errorf("%s: %w", *specPath, err)
		}
		misses := reach.FormatReach(cmd.ErrOrStderr(), reach.Check(cmd.Context(), probes, *timeout))
		fmt.Fprintln(cmd.OutOrStdout(), misses)
		return nil
	}
	return cmd
}
