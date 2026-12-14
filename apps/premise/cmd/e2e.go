package cmd

import (
	"fmt"
	"strings"

	core "github.com/cloudvoyant/premise/libs/core"
	"github.com/spf13/cobra"
)

// Public API -----------------------------------------------------------------

// E2ECommand creates the e2e command.
func E2ECommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "e2e <project> [local|preview|dev|stage|prod] [flags...]",
		Short: "Run a project's E2E stage against a local or remote environment",
		Long: `Run a project's E2E stage against local, preview, dev, stage, or prod.

If the project defines an e2e Mise task, Premise runs that hook with the target
environment and forwarded flags. Otherwise Premise falls back to e2e/<project>
and runs install -> build -> test <env> [flags...] -> clean.

Premise flags:
  --branch <name>    Branch identity for preview environments
  --backend <value>  Backend name or direct URL for remote environments

All other flags (such as --record, --playback, --live, --smoke, --extended, or
--filter) are forwarded directly to the project's e2e or test task.`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			parsed, showHelp, err := parseE2ECommandArgs(args, true)
			if err != nil {
				return err
			}
			if showHelp {
				return cmd.Help()
			}
			root, err := premiseRoot()
			if err != nil {
				return err
			}
			return core.RunE2E(cmd.Context(), root, parsed, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	return command
}

// Private helpers ------------------------------------------------------------

func parseE2ECommandArgs(args []string, requireProject bool) (core.E2EOptions, bool, error) {
	var options core.E2EOptions
	var forwarded []string
	seenEnv := false
	seenForwardedFlag := false

	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			forwarded = append(forwarded, args[index+1:]...)
			break
		}
		if (arg == "-h" || arg == "--help") && requireProject && options.Project == "" && len(forwarded) == 0 {
			return core.E2EOptions{}, true, nil
		}
		if arg == "--branch" || strings.HasPrefix(arg, "--branch=") {
			value, next, err := consumeOptionValue(args, index, "--branch")
			if err != nil {
				return core.E2EOptions{}, false, err
			}
			options.Branch = value
			index = next
			continue
		}
		if arg == "--backend" || strings.HasPrefix(arg, "--backend=") {
			value, next, err := consumeOptionValue(args, index, "--backend")
			if err != nil {
				return core.E2EOptions{}, false, err
			}
			options.Backend = value
			index = next
			continue
		}
		if strings.HasPrefix(arg, "-") {
			seenForwardedFlag = true
			forwarded = append(forwarded, arg)
			continue
		}
		if requireProject && options.Project == "" {
			options.Project = arg
			continue
		}
		if !seenEnv && !seenForwardedFlag {
			options.Environment = arg
			seenEnv = true
			continue
		}
		forwarded = append(forwarded, arg)
	}

	if requireProject && options.Project == "" {
		return core.E2EOptions{}, false, fmt.Errorf("expected project name: pm e2e <project> [local|preview|dev|stage|prod] [flags...]")
	}
	if options.Environment == "" {
		options.Environment = "local"
	}
	options.Args = forwarded
	return options, false, nil
}

func consumeOptionValue(args []string, index int, flagName string) (string, int, error) {
	arg := args[index]
	if value, ok := strings.CutPrefix(arg, flagName+"="); ok {
		return value, index, nil
	}
	if index+1 >= len(args) {
		return "", index, fmt.Errorf("flag %q requires a value", flagName)
	}
	return args[index+1], index + 1, nil
}
