package main

import "github.com/spf13/cobra"

// appCmd is the `app` group: the list and operate commands of Applications
// (app_operate.go).
func appCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "app", Short: "Applications"}
	cmd.AddCommand(appOperateCommands()...)
	return cmd
}
