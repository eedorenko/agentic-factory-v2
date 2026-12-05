//go:build !integration

package cli

import (
	"bytes"
	"errors"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runObservability runs the observability command tree in-process and returns the exit code
// (0 unless the command returned an ExitCodeError) with what it wrote to each stream.
func runObservability(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := NewObservabilityCommand()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	var exit *ExitCodeError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		code = exit.Code
	default:
		code = 1
	}
	return code, out.String(), errBuf.String()
}

func TestCommandPrintsTheExperimentalNoticeOnStderrNeverOnStdout(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"dashboards", "validate"}, {"dashboards", "build", "--check", "--output", t.TempDir()}, {"dashboards", "import", "--dry-run"}, {"dashboards"}, {"dashboards", "nope"}} {
		_, out, errText := runObservability(t, args...)
		assert.Regexp(t, `(?m)^Experimental: gh aw observability`, errText, "%v", args)
		assert.NotContains(t, out, "Experimental: gh aw observability", "%v wrote the notice to stdout", args)
	}
}

func TestCommandHelpBeginsWithExperimental(t *testing.T) {
	t.Parallel()

	cmd := NewObservabilityCommand()
	assert.Regexp(t, `^Experimental:`, cmd.Short)
	dashboards, _, err := cmd.Find([]string{"dashboards"})
	require.NoError(t, err)
	assert.Regexp(t, `^Experimental:`, dashboards.Short)
	for _, sub := range dashboards.Commands() {
		assert.Regexp(t, `^Experimental:`, sub.Short, sub.Name())
	}
	code, out, _ := runObservability(t, "dashboards", "build", "--help")
	assert.Equal(t, 0, code)
	assert.Regexp(t, `^Experimental:`, out)
}

func TestCommandDashboardsProvidesExactlyBuildExtractValidateAndImport(t *testing.T) {
	t.Parallel()

	cmd := NewObservabilityCommand()
	var direct []string
	for _, c := range cmd.Commands() {
		direct = append(direct, c.Name())
	}
	assert.Equal(t, []string{"dashboards"}, direct, "the observability group defines no build, extract, validate or import directly")

	dashboards, _, err := cmd.Find([]string{"dashboards"})
	require.NoError(t, err)
	var names []string
	for _, c := range dashboards.Commands() {
		names = append(names, c.Name())
	}
	assert.ElementsMatch(t, []string{"build", "extract", "validate", "import"}, names)

	for _, verb := range []string{"build", "extract", "validate", "import"} {
		code, _, _ := runObservability(t, verb)
		assert.Equal(t, 2, code, "unscoped %s is a usage error", verb)
	}
	code, _, _ := runObservability(t, "dashboards", "publish")
	assert.Equal(t, 2, code)
}

func TestCommandUsageErrorsExitTwoAndEveryDashboardsCommandTakesDefinitions(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"dashboards", "validate", "--bogus"}, {"dashboards", "build", "--force"}, {"dashboards", "extract"}, {"dashboards", "import", "--token", "x"}} {
		code, _, _ := runObservability(t, args...)
		assert.Equal(t, 2, code, "%v", args)
	}
	cmd := NewObservabilityCommand()
	dashboards, _, err := cmd.Find([]string{"dashboards"})
	require.NoError(t, err)
	for _, sub := range dashboards.Commands() {
		assert.NotNil(t, sub.Flags().Lookup("definitions"), "%s accepts --definitions", sub.Name())
	}
	import_, _, err := cmd.Find([]string{"dashboards", "import"})
	require.NoError(t, err)
	assert.Nil(t, import_.Flags().Lookup("token"), "there is no token flag (OBS-038)")

	code, out, _ := runObservability(t, "dashboards", "validate")
	assert.Equal(t, 0, code)
	assert.Regexp(t, regexp.MustCompile(`definitions are valid: 15 SLIs, 7 dashboards, 48 panels`), out)
}
