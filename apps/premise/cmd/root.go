// Package cmd defines the premise CLI command tree.
package cmd

import (
	"fmt"
	"github.com/cloudvoyant/premise/libs/core/backends"
	"os"

	core "github.com/cloudvoyant/premise/libs/core"
	"github.com/spf13/cobra"
)

// Public API -----------------------------------------------------------------

var rootCmd = &cobra.Command{
	Use:   "pm",
	Short: "Convention-driven project lifecycle toolkit built on Mise",
	Long: `premise scaffolds monorepo projects from template registries, keeps
projects converged on their templates, and runs lifecycle tasks in CI.`,
	SilenceUsage: true,
}

// Execute runs the root command.
func Execute(miseTemplate string, assets ...core.WorkflowAsset) {
	if err := backends.RegisterPackageManagers(); err != nil {
		fmt.Fprintln(rootCmd.ErrOrStderr(), err)
		os.Exit(1)
	}
	scaffold := core.WorkspaceScaffold{
		MiseTemplate:   miseTemplate,
		WorkflowAssets: assets,
	}
	rootCmd.AddCommand(InitCommand(scaffold), InfraCommand(scaffold))
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func init() {
	rootCmd.AddCommand(
		CICommand(),
		ConfigCommand(),
		DeployCommand(),
		E2ECommand(),
		MigrateCommand(),
		GenerateCommand(),
		InstallCommand(),
		ProjectsCommand(),
		ReleaseCommand(),
		RunCommand(),
		SecretsCommand(),
		TemplateCommand(),
		UpdateCommand(),
		VersionCommand(),
	)
}
