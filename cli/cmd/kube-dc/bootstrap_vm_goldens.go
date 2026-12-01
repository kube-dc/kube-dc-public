package main

import (
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/spf13/cobra"
)

func bootstrapVMGoldensCmd(fleetRepo *string) *cobra.Command {
	var families []string
	cmd := &cobra.Command{
		Use:   "vm-goldens TARGET",
		Short: "Prepare Block golden image imports for an existing Fleet target",
		Long: "Add prepared Block golden images to the target in the local Fleet checkout. " +
			"Review the proposed imports and retained snapshots before committing them. Promote an image through the target's GoldenImageSelection.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fleet, err := resolveFleetRepo(*fleetRepo)
			if err != nil {
				return err
			}
			return clusterinit.PrepareCatalogBlockGoldens(fleet, args[0], families, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringSliceVar(&families, "family", nil, "Catalog family to prepare. Repeat for multiple families. Defaults to all prepared families")
	return cmd
}
