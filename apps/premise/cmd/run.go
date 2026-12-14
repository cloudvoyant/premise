package cmd

import (
	"errors"
	"fmt"
	"strings"

	core "github.com/cloudvoyant/premise/libs/core"
	"github.com/spf13/cobra"
)

// Public API -----------------------------------------------------------------

// RunCommand creates the run command.
func RunCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "run <task|project:task> [args...]",
		Short: "Run a workspace or generated-project task",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := premiseRoot()
			if err != nil {
				return err
			}
			selector, taskArguments := args[0], args[1:]
			if project, task, isProjectTask := strings.Cut(selector, ":"); isProjectTask {
				if project == "" || task == "" {
					return fmt.Errorf("invalid project task %q: expected project:task", selector)
				}
				if task == "e2e" {
					e2eArgs := taskArguments
					if len(e2eArgs) > 0 && e2eArgs[0] == "--" {
						e2eArgs = e2eArgs[1:]
					}
					parsed, _, err := parseE2ECommandArgs(e2eArgs, false)
					if err != nil {
						return err
					}
					parsed.Project = project
					err = core.RunE2E(cmd.Context(), root, parsed, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
					if !errors.Is(err, core.ErrProjectNotFound) {
						return err
					}
				} else {
					err := core.RunProjectTask(cmd.Context(), root, project, task, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), taskArguments...)
					if !errors.Is(err, core.ErrProjectNotFound) {
						return err
					}
				}
			}
			return core.RunRootTask(cmd.Context(), root, selector, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), taskArguments...)
		},
	}
	command.Flags().SetInterspersed(false)

	return command
}
