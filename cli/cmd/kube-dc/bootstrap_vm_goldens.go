package main

import (
	"fmt"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/spf13/cobra"
)

func bootstrapVMGoldensCmd(fleetRepo *string) *cobra.Command {
	var families []string
	var previous string
	cmd := &cobra.Command{
		Use:   "vm-goldens TARGET",
		Short: "Prepare Block golden image imports for an existing Fleet target",
		Long: "Add prepared Block golden images to the target in the local Fleet checkout. " +
			"Review the proposed imports and retained snapshots before committing them. Promote an image through the target's GoldenImageSelection.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("move-from-config") {
				if previous == "" {
					return fmt.Errorf("--move-from-config requires a saved cluster-config.env")
				}
				// Honor the selected checkout, even if it is missing. Never
				// fall back to another installation for a move.
				fleet, _, err := bootstrapLandingRepo(*fleetRepo)
				if err != nil {
					return err
				}
				return clusterinit.MoveCatalogBlockGoldens(fleet, args[0], previous, cmd.OutOrStdout())
			}
			fleet, err := resolveFleetRepo(*fleetRepo)
			if err != nil {
				return err
			}
			return clusterinit.PrepareCatalogBlockGoldens(fleet, args[0], families, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringSliceVar(&families, "family", nil, "Catalog family to prepare. Repeat for multiple families. Defaults to all prepared families")
	cmd.Flags().StringVar(&previous, "move-from-config", "", "Move every generated Block selection from a saved cluster-config.env to the current profile. Retains the old imports")
	cmd.MarkFlagsMutuallyExclusive("family", "move-from-config")
	var old, kubeconfig, uid, resume string
	var apply bool
	change := &cobra.Command{
		Use:   "switch-class TARGET",
		Short: "Preview the prepared-images annotation move between two verified classes",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fleet, _, err := bootstrapLandingRepo(*fleetRepo)
			if err != nil {
				return err
			}
			return clusterinit.SwitchPreparedClass(cmd.Context(), fleet, args[0], old, kubeconfig, uid, resume, apply, cmd.OutOrStdout())
		},
	}
	change.Flags().StringVar(&old, "from-config", "", "Saved cluster-config.env for the old profile")
	change.Flags().StringVar(&kubeconfig, "kubeconfig", "", "Explicit admin kubeconfig for the target")
	change.Flags().StringVar(&uid, "cluster-uid", "", "Expected kube-system namespace UID")
	change.Flags().StringVar(&resume, "resume-after-removal", "", "Complete an interrupted external move with no active opt-in. Supply the original SOURCE_UID,TARGET_UID pair from the preview")
	change.Flags().BoolVar(&apply, "apply", false, "Persist the move during the approved maintenance window")
	for _, name := range []string{"from-config", "kubeconfig", "cluster-uid"} {
		_ = change.MarkFlagRequired(name)
	}
	cmd.AddCommand(change)
	return cmd
}
