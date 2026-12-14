package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests ----------------------------------------------------------------------

func TestParseE2ECommandArgs(t *testing.T) {
	t.Run("when only project is provided", func(t *testing.T) {
		parsed, showHelp, err := parseE2ECommandArgs([]string{"web"}, true)

		t.Run("it defaults environment to local with no forwarded args", func(t *testing.T) {
			require.NoError(t, err)
			assert.False(t, showHelp)
			assert.Equal(t, "web", parsed.Project)
			assert.Equal(t, "local", parsed.Environment)
			assert.Empty(t, parsed.Args)
		})
	})

	t.Run("when flags follow project without explicit environment", func(t *testing.T) {
		parsed, showHelp, err := parseE2ECommandArgs([]string{"web", "--record", "--filter", "auth"}, true)

		t.Run("it defaults environment to local and forwards all flags", func(t *testing.T) {
			require.NoError(t, err)
			assert.False(t, showHelp)
			assert.Equal(t, "web", parsed.Project)
			assert.Equal(t, "local", parsed.Environment)
			assert.Equal(t, []string{"--record", "--filter", "auth"}, parsed.Args)
		})
	})

	t.Run("when environment, premise flags, and e2e flags are combined", func(t *testing.T) {
		parsed, showHelp, err := parseE2ECommandArgs([]string{
			"web",
			"preview",
			"--branch",
			"feature/login",
			"--backend=gs://state/app",
			"--playback",
			"--extended",
		}, true)

		t.Run("it extracts premise options and forwards e2e flags verbatim", func(t *testing.T) {
			require.NoError(t, err)
			assert.False(t, showHelp)
			assert.Equal(t, "web", parsed.Project)
			assert.Equal(t, "preview", parsed.Environment)
			assert.Equal(t, "feature/login", parsed.Branch)
			assert.Equal(t, "gs://state/app", parsed.Backend)
			assert.Equal(t, []string{"--playback", "--extended"}, parsed.Args)
		})
	})

	t.Run("when project is omitted for pm e2e", func(t *testing.T) {
		_, _, err := parseE2ECommandArgs(nil, true)

		t.Run("it rejects missing project name", func(t *testing.T) {
			require.Error(t, err)
			assert.Contains(t, err.Error(), "expected project name")
		})
	})
}
