package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/github/gh-aw/pkg/cli/observability"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/spf13/cobra"
)

// experimentalNoticeAnnotation marks a command whose invocation prints the experimental notice.
const experimentalNoticeAnnotation = "observability.experimental"

// NewObservabilityCommand creates the `observability` command group. It owns no behaviour of
// its own: each topic is a subcommand group, so a new topic can be added without changing an
// existing command (spec section 8). Everything under it is experimental (OBS-032).
func NewObservabilityCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "observability",
		Short: "Experimental: tools for observing gh-aw workflows",
		Long: `Experimental: tools for observing gh-aw workflows.

Topics:
  dashboards   Experimental: build and publish Grafana dashboards and alert rules

This command group is experimental. Flags, output formats, exit codes and the definition
schema may change in any release without notice.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards build
  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards validate`,
		Annotations: map[string]string{experimentalNoticeAnnotation: "true"},
		// Accept any args so groupRunE reports unknown subcommands (exit 2) whether or not the group has a parent;
		// without it a standalone root group would fail with Cobra's own error (exit 1).
		Args: cobra.ArbitraryArgs,
		RunE: groupRunE,
	}
	// Cobra answers --help without running RunE, so the notice is printed by the help function,
	// which the subcommands inherit (OBS-032).
	cmd.SetHelpFunc(observabilityHelp)
	cmd.SetFlagErrorFunc(observabilityFlagError)
	cmd.AddCommand(newObservabilityDashboardsCommand())
	return cmd
}

func newObservabilityDashboardsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dashboards",
		Short: "Experimental: build and publish Grafana dashboards and alert rules",
		Long: `Experimental: build and publish Grafana dashboards and alert rules from SLI definitions.

The command reads slis.yaml and dashboards.yaml (the embedded set by default), validates them
against their JSON Schemas, expands the PromQL templates and writes one Grafana dashboard per
definition plus a Prometheus rule file. It needs no compiled workflow, repository checkout or
GitHub authentication. Only import needs network access.

Every command accepts --definitions <dir> (default: the embedded definition set); for extract it
names the base definitions.
Exit codes: 0 success, 1 validation, build or import failure, 2 usage error.`,
		Annotations: map[string]string{experimentalNoticeAnnotation: "true"},
		Args:        cobra.ArbitraryArgs,
		RunE:        groupRunE,
	}
	cmd.SetFlagErrorFunc(observabilityFlagError)
	cmd.AddCommand(newObservabilityBuildCommand(), newObservabilityExtractCommand(), newObservabilityValidateCommand(), newObservabilityImportCommand())
	return cmd
}

// groupRunE runs a group command without a subcommand: it shows the help and is a usage error.
func groupRunE(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		printExperimentalNotice(cmd)
		fmt.Fprintf(cmd.ErrOrStderr(), "unknown command %q for %q\n\n", args[0], cmd.CommandPath())
		_ = cmd.Usage()
		return &ExitCodeError{Code: observability.ExitUsage}
	}
	printExperimentalNotice(cmd)
	_ = cmd.Usage()
	return &ExitCodeError{Code: observability.ExitUsage}
}

// observabilityHelp prints the experimental notice on standard error, then the help on standard output.
func observabilityHelp(cmd *cobra.Command, _ []string) {
	printExperimentalNotice(cmd)
	if cmd.Long != "" {
		fmt.Fprintln(cmd.OutOrStdout(), cmd.Long)
		fmt.Fprintln(cmd.OutOrStdout())
	}
	fmt.Fprint(cmd.OutOrStdout(), cmd.UsageString())
}

func printExperimentalNotice(cmd *cobra.Command) {
	// The notice names the command as `gh aw observability ...` even when the group runs standalone in a test.
	path := cmd.CommandPath()
	if i := strings.Index(path, "observability"); i >= 0 {
		path = string(constants.CLIExtensionPrefix) + " " + path[i:]
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "Experimental: %s may change without notice.\n", path)
}

// observabilityIO wires a command to the process: standard streams, environment and directory.
func observabilityIO(cmd *cobra.Command) observability.IO {
	cwd, _ := os.Getwd()
	return observability.IO{
		Stdout: cmd.OutOrStdout(),
		Stderr: cmd.ErrOrStderr(),
		Env: observability.Env{
			Lookup: os.Getenv, //nolint:osgetenvlibrary // GRAFANA_URL, GRAFANA_TOKEN and PROM_DS_UID are read by design (OBS-038)
			Cwd:    cwd,
		},
	}
}

// exitWith turns a command result into the process exit code (spec OBS-033). Failures have
// already been reported on standard error, so the error carries only the code.
func exitWith(cmd *cobra.Command, code int, err error) error {
	var usage *observability.UsageError
	if errors.As(err, &usage) {
		fmt.Fprintln(cmd.ErrOrStderr(), usage.Msg)
		fmt.Fprintln(cmd.ErrOrStderr())
		_ = cmd.Usage()
		return &ExitCodeError{Code: observability.ExitUsage}
	}
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), err.Error())
		return &ExitCodeError{Code: observability.ExitFailure}
	}
	if code != observability.ExitOK {
		return &ExitCodeError{Code: code}
	}
	return nil
}

// observabilityFlagError makes an unknown or malformed flag a usage error (exit 2).
func observabilityFlagError(cmd *cobra.Command, err error) error {
	printExperimentalNotice(cmd)
	fmt.Fprintln(cmd.ErrOrStderr(), err.Error())
	fmt.Fprintln(cmd.ErrOrStderr())
	_ = cmd.Usage()
	return &ExitCodeError{Code: observability.ExitUsage}
}

func newObservabilityBuildCommand() *cobra.Command {
	var opts observability.BuildOptions
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Experimental: build dashboards and alert rules from definitions",
		Long: `Experimental: build dashboards and alert rules from definitions.

Validates the definitions, then writes dashboards/*.json and alerts/alerts.rules.yml into the
output directory. It writes only the files it generates and deletes nothing. With --check it
writes nothing and exits 1 if a generated file differs, is missing or is unexpected.

With --init-definitions it writes the embedded slis.yaml and dashboards.yaml into a directory as
a starting point for customisation, then exits.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards build
  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards build --output ./out --check
  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards build --init-definitions ./my-definitions`,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{experimentalNoticeAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			printExperimentalNotice(cmd)
			opts.InitRequested = cmd.Flags().Changed("init-definitions")
			code, err := observability.Build(observabilityIO(cmd), opts)
			return exitWith(cmd, code, err)
		},
	}
	cmd.SetFlagErrorFunc(observabilityFlagError)
	cmd.Flags().StringVar(&opts.Definitions, "definitions", "", "Directory containing slis.yaml and dashboards.yaml (default: the embedded set)")
	cmd.Flags().StringVar(&opts.Output, "output", "", "Directory for dashboards/*.json and alerts/alerts.rules.yml (default: "+observability.DefaultOutput+")")
	cmd.Flags().BoolVar(&opts.Check, "check", false, "Write nothing; exit 1 if a generated file differs, is missing or is unexpected")
	cmd.Flags().StringVar(&opts.InitDefinitions, "init-definitions", "", "Write the embedded slis.yaml and dashboards.yaml into this directory, then exit")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "With --init-definitions, overwrite existing files")
	return cmd
}

func newObservabilityExtractCommand() *cobra.Command {
	var opts observability.ExtractOptions
	cmd := &cobra.Command{
		Use:   "extract",
		Short: "Experimental: turn Grafana dashboard JSON back into definitions",
		Long: `Experimental: turn Grafana dashboard JSON back into definitions (the reverse of build).

Reads dashboard JSON from --from (one file, or a directory of *.json files such as the dashboards/
directory that build writes) and writes slis.yaml and dashboards.yaml into --output. Use it after
editing a dashboard in the Grafana UI, so the change is captured in source control. Nothing is
written when the result is not a valid definition set, and existing files are not overwritten
without --force.

Limits (this is a lossy direction):
  - PromQL is written as literal targets. Template calls and SLI derivation are not recovered, so
    extracted panels no longer follow later changes to slis.yaml.
  - slis.yaml is copied from the base definitions (--definitions, default the embedded set). SLI
    queries, SLOs and alerts cannot be recovered from dashboards. SLI links come from panel descriptions.
  - A dashboard that extract writes replaces the base dashboard with the same uid; the base
    dashboards that were not extracted are kept.
  - Features the definition format cannot express (other panel types, custom variables, panels
    without queries, time range, refresh) are reported as warnings on standard error and dropped.
    Panel ids are renumbered.
  - The dashboard tier is taken from a tier tag, else from the uid.
  - A dashboard must have at least one panel before its first row. A dashboard that starts with a
    row is rejected, because the definition format needs a leading panel list.

For dashboards written by build, build, extract and build again gives identical JSON.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards extract --from ./observability/grafana --output ./my-definitions
  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards extract --from ./exported/my-dashboard.json --output ./my-definitions --force`,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{experimentalNoticeAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			printExperimentalNotice(cmd)
			code, err := observability.Extract(observabilityIO(cmd), opts)
			return exitWith(cmd, code, err)
		},
	}
	cmd.SetFlagErrorFunc(observabilityFlagError)
	cmd.Flags().StringVar(&opts.From, "from", "", "Dashboard JSON file, or a directory of *.json files (or holding a dashboards/ subdirectory) (required)")
	cmd.Flags().StringVar(&opts.Output, "output", "", "Directory for slis.yaml and dashboards.yaml (default: "+observability.DefaultExtractOutput+")")
	cmd.Flags().StringVar(&opts.Definitions, "definitions", "", "Base definitions: the source of slis.yaml and of the dashboards that are not extracted (default: the embedded set)")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "Overwrite existing files in --output")
	return cmd
}

func newObservabilityValidateCommand() *cobra.Command {
	var opts observability.ValidateOptions
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Experimental: check definitions without writing anything",
		Long: `Experimental: check definitions without writing anything.

Validates both files against their JSON Schemas, checks the cross-field rules and expands every
SLI query at fleet and workflow scope. It performs no file writes and no network access.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards validate
  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards validate --definitions ./my-definitions --json`,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{experimentalNoticeAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			printExperimentalNotice(cmd)
			code, err := observability.Validate(observabilityIO(cmd), opts)
			return exitWith(cmd, code, err)
		},
	}
	cmd.SetFlagErrorFunc(observabilityFlagError)
	cmd.Flags().StringVar(&opts.Definitions, "definitions", "", "Directory containing slis.yaml and dashboards.yaml (default: the embedded set)")
	cmd.Flags().BoolVar(&opts.JSON, "json", false, "Print errors as a JSON array of {file, path, message} on standard output")
	return cmd
}

func newObservabilityImportCommand() *cobra.Command {
	var opts observability.ImportOptions
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Experimental: push generated dashboards to a Grafana instance",
		Long: `Experimental: push generated dashboards to a Grafana instance.

Validates and generates (or reads --from) in memory, ensures the folder exists, then overwrites
each dashboard by uid, so a second run leaves Grafana unchanged. Alert rules are not imported:
load alerts/alerts.rules.yml into Prometheus or your ruler.

The token is read from the GRAFANA_TOKEN environment variable only. There is no flag for it.
Plain http is accepted only for loopback hosts unless --allow-insecure-http is given.`,
		Example: `  GRAFANA_TOKEN=<service-account-token> ` + string(constants.CLIExtensionPrefix) + ` observability dashboards import \
    --url https://grafana.example.com --datasource-uid <uid> --folder "gh-aw" --verify
  ` + string(constants.CLIExtensionPrefix) + ` observability dashboards import --dry-run`,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{experimentalNoticeAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			printExperimentalNotice(cmd)
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			code, err := observability.Import(ctx, observabilityIO(cmd), opts)
			return exitWith(cmd, code, err)
		},
	}
	cmd.SetFlagErrorFunc(observabilityFlagError)
	cmd.Flags().StringVar(&opts.URL, "url", "", "Grafana base URL (default: $GRAFANA_URL)")
	cmd.Flags().StringVar(&opts.DatasourceUID, "datasource-uid", "", "UID of the Prometheus data source (default: $PROM_DS_UID)")
	cmd.Flags().StringVar(&opts.Folder, "folder", "", "Folder to import into, created if absent (default: "+observability.DefaultFolder+")")
	cmd.Flags().StringVar(&opts.Definitions, "definitions", "", "Directory containing slis.yaml and dashboards.yaml (default: the embedded set)")
	cmd.Flags().StringVar(&opts.From, "from", "", "Import the dashboards/*.json files already in this directory instead of generating")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Print each dashboard uid, title and target folder; make no network request")
	cmd.Flags().BoolVar(&opts.Verify, "verify", false, "After import, run every panel and variable query and report OK, NO DATA or ERROR")
	cmd.Flags().BoolVar(&opts.AllowInsecureHTTP, "allow-insecure-http", false, "Permit a non-loopback http:// URL")
	return cmd
}
