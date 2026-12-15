package cmd

import (
	"github.com/cloudvoyant/premise/libs/core"
	"github.com/cloudvoyant/premise/libs/core/extensions"
	"github.com/cloudvoyant/premise/libs/core/providers"
	"github.com/spf13/cobra"
)

// Public API -----------------------------------------------------------------

func SecretsCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "secrets",
		Short: "Pull local secrets and push CI secrets or variables",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	command.AddCommand(SecretsPullCommand(), SecretsPushCommand())
	return command
}

func SecretsPullCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "pull",
		Short: "Generate env files or export secrets to stdout",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := premiseRoot()
			if err != nil {
				return err
			}
			project, _ := cmd.Flags().GetString("project")
			environment, _ := cmd.Flags().GetString("env")
			branch, _ := cmd.Flags().GetString("branch")
			format, _ := cmd.Flags().GetString("format")
			if environment == "preview" && branch == "" {
				branch, err = extensions.CurrentFeatureBranch(cmd.Context(), root)
			}
			if err != nil {
				return err
			}
			if format != "" {
				return core.ExportSecrets(cmd.Context(), root, project, environment, branch, format, cmd.OutOrStdout())
			}
			return core.PullProjectSecrets(cmd.Context(), root, project, environment, branch)
		},
	}
	command.Flags().String("env", "dev", "Application environment: dev, stage, prod, preview")
	command.Flags().String("project", "", "Application project; defaults to all projects with secrets:pull")
	command.Flags().String("branch", "", "Feature branch identity for preview")
	command.Flags().String("format", "", "Export secrets to stdout without writing files: shell, dotenv, or json")
	return command
}

func SecretsPushCommand() *cobra.Command {
	var opts core.PushSecretsOptions
	var scope providers.CISecretScope
	command := &cobra.Command{
		Use:   "push",
		Short: "Push CI secrets and variables to GitHub Actions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := premiseRoot()
			if err != nil {
				return err
			}
			opts.Scope = scope
			_, err = core.PushCISecrets(cmd.Context(), root, opts, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
			return err
		},
	}
	command.Flags().StringVar(&opts.Provider, "provider", "github", "CI secret store provider (github)")
	command.Flags().StringVar(&scope.Org, "org", "", "Target GitHub organization")
	command.Flags().StringVar(&scope.Repo, "repo", "", "Target GitHub repository (owner/name)")
	command.Flags().StringVar(&scope.Env, "env", "", "Target GitHub Actions environment")
	command.Flags().StringVar(&scope.Visibility, "visibility", "", "Organization visibility: all, private, or selected")
	command.Flags().StringSliceVar(&scope.Repos, "repos", nil, "Repositories granted access when --visibility selected")
	command.Flags().StringVar(&opts.FromFnox, "from-fnox", "", "Path to fnox.toml to export secrets from")
	command.Flags().StringVar(&opts.Profile, "profile", "", "fnox profile to export (defaults to ci when declared)")
	command.Flags().StringArrayVar(&opts.SecretFiles, "secret-file", nil, "Dotenv file of secrets to push (repeatable)")
	command.Flags().StringArrayVar(&opts.VarFiles, "var-file", nil, "Dotenv file of CI variables to push (repeatable)")
	command.Flags().StringArrayVar(&opts.Secrets, "secret", nil, "Secret KEY=VALUE or KEY from environment (repeatable)")
	command.Flags().StringArrayVar(&opts.Vars, "var", nil, "CI variable KEY=VALUE or KEY from environment (repeatable)")
	command.Flags().BoolVar(&opts.FromStdin, "stdin", false, "Read secrets as JSON or dotenv from stdin")
	command.Flags().BoolVar(&opts.Bundle, "bundle", false, "Pack all secrets into a single PREMISE_CI_SECRETS JSON secret")
	command.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Print a redacted sync plan without writing remotely")
	return command
}
