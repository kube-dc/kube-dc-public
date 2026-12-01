package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

func bootstrapManagedSSHImagesCmd(fleetRepo *string) *cobra.Command {
	var releasePath string
	var validate bool
	var publicStarter bool
	cmd := &cobra.Command{
		Use:   "managed-ssh-images [TARGET]",
		Short: "Prepare managed SSH image imports for an existing Fleet target",
		Long: "Add a qualified image release to the local Fleet checkout for a KubeVirt target using Ceph or its configured external CSI profile. " +
			"Review the generated changes before committing them. Image approvals and existing VM disks are separate.",
		Args: func(cmd *cobra.Command, args []string) error {
			if publicStarter && !validate {
				return fmt.Errorf("--public-starter requires --validate")
			}
			if validate {
				if releasePath == "" || len(args) != 0 {
					return fmt.Errorf("--validate requires --release PATH and no target")
				}
				return nil
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if validate {
				digest, err := clusterinit.ValidateManagedSSHImageRelease(releasePath, publicStarter)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), digest)
				return nil
			}
			repo, err := resolveFleetRepo(*fleetRepo)
			if err != nil {
				return err
			}
			return clusterinit.PrepareManagedSSHImages(repo, args[0], releasePath, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&releasePath, "release", "", "Path to a qualified managed-ssh-images.json release manifest (defaults to the Fleet release)")
	cmd.Flags().BoolVar(&validate, "validate", false, "Validate the release and print its SHA-256 digest")
	cmd.Flags().BoolVar(&publicStarter, "public-starter", false, "Reject site-specific CDI HTTP references during validation")
	return cmd
}
