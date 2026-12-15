package cmd

import (
	"fmt"

	core "github.com/cloudvoyant/premise/libs/core"
	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
)

// Public API -----------------------------------------------------------------

// ConfigCommand manages global Premise configuration.
func ConfigCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "config",
		Short: "Inspect and update global Premise configuration",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	command.AddCommand(ConfigShowCommand(), ConfigSetCommand())
	return command
}

// ConfigShowCommand prints the active global Premise configuration.
func ConfigShowCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "show",
		Short: "Show global Premise configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := core.LoadGlobalConfig()
			if err != nil {
				return err
			}
			encoded, err := yaml.Marshal(&cfg)
			if err != nil {
				return fmt.Errorf("encode global configuration: %w", err)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), string(encoded))
			return err
		},
	}
	return command
}

// ConfigSetCommand updates one key in the global Premise configuration file.
func ConfigSetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a global Premise configuration value",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := core.GlobalConfigPath()
			if err != nil {
				return err
			}
			if err := core.SetGlobalConfigValue(path, args[0], args[1]); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Updated %s in %s\n", args[0], path)
			return err
		},
	}
	return command
}
