package observability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/github/gh-aw/observability/grafana"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var log = logger.New("cli:observability")

// Exit codes (OBS-033).
const (
	ExitOK      = 0
	ExitFailure = 1 // a validation, generation or deploy failure
	ExitUsage   = 2
)

// DefaultOutput and DefaultFolder are the defaults of --output and --folder.
const (
	DefaultOutput = "./observability/grafana"
	DefaultFolder = "gh-aw"
)

// Env is the process environment the commands read. The commands never touch os.Getenv, so tests
// can run them in-process with any environment.
type Env struct {
	Lookup func(key string) string
	Cwd    string
}

func (e Env) get(key string) string {
	if e.Lookup == nil {
		return ""
	}
	return e.Lookup(key)
}

// IO is where a command writes. Standard output stays machine readable (OBS-032).
type IO struct {
	Stdout, Stderr io.Writer
	Env            Env
	Timeout        time.Duration // deploy request timeout; zero means DefaultTimeout
}

func (c IO) outf(format string, args ...any) { fmt.Fprintf(c.Stdout, format+"\n", args...) }
func (c IO) errf(format string, args ...any) { fmt.Fprintf(c.Stderr, format+"\n", args...) }

// UsageError reports a bad command line; the command exits with 2.
type UsageError struct{ Msg string }

func (e *UsageError) Error() string { return e.Msg }

func usagef(format string, args ...any) error { return &UsageError{Msg: fmt.Sprintf(format, args...)} }

// definitionFiles are the two files of a definition set.
var definitionFiles = []string{definitionsFile, dashboardsFile}

// DefinitionsFS returns the definition set in dir, or the embedded set when dir is empty.
func DefinitionsFS(dir string, env Env) (fs.FS, error) {
	if dir == "" {
		return fs.Sub(grafana.Files, "definitions")
	}
	return os.DirFS(resolve(env, dir)), nil
}

func resolve(env Env, path string) string {
	if filepath.IsAbs(path) || env.Cwd == "" {
		return path
	}
	return filepath.Join(env.Cwd, path)
}

// reportError prints every issue of a definition error, or the plain message.
func reportError(c IO, err error) {
	var de *DefinitionError
	if errors.As(err, &de) && len(de.Issues) > 0 {
		for _, issue := range de.Issues {
			c.errf("%s", strings.TrimPrefix(issue.String(), ": "))
		}
		return
	}
	c.errf("%s", err.Error())
}

// ---------------------------------------------------------------- build

// BuildOptions are the flags of `build`.
type BuildOptions struct {
	Definitions     string
	Output          string
	Check           bool
	InitDefinitions string
	InitRequested   bool
	Force           bool
}

// Build builds dashboards and alert rules, checks them, or writes the starter definitions.
func Build(c IO, o BuildOptions) (int, error) {
	if o.InitRequested {
		if o.Definitions != "" || o.Output != "" || o.Check {
			return ExitUsage, usagef("--init-definitions cannot be combined with --definitions, --output or --check")
		}
		return initDefinitions(c, o.InitDefinitions, o.Force)
	}
	if o.Force {
		return ExitUsage, usagef("--force only applies to --init-definitions")
	}
	fsys, err := DefinitionsFS(o.Definitions, c.Env)
	if err != nil {
		return ExitFailure, err
	}
	defs, err := LoadDefinitions(fsys)
	if err != nil {
		reportError(c, err)
		return ExitFailure, nil
	}
	outputs, err := defs.Build()
	if err != nil {
		c.errf("build failed: %s", err)
		return ExitFailure, nil
	}
	log.Printf("Generated %d files from %d SLIs and %d dashboards", len(outputs), len(defs.SLIs), len(defs.Dashboards))
	outDir := resolve(c.Env, orDefault(o.Output, DefaultOutput))
	if o.Check {
		return checkOutputs(c, outDir, outputs)
	}
	for _, out := range outputs {
		file := filepath.Join(outDir, filepath.FromSlash(out.Path))
		if err := os.MkdirAll(filepath.Dir(file), constants.DirPermPublic); err != nil {
			c.errf("build failed: %s", err)
			return ExitFailure, nil
		}
		if err := os.WriteFile(file, []byte(out.Content), constants.FilePermPublic); err != nil {
			c.errf("build failed: %s", err)
			return ExitFailure, nil
		}
		c.outf("wrote %s", out.Path)
	}
	return ExitOK, nil
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func readIfExists(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// checkOutputs compares the generated files with those in outDir; it writes nothing.
func checkOutputs(c IO, outDir string, outputs []Output) (int, error) {
	var problems []string
	expected := map[string]bool{}
	for _, out := range outputs {
		expected[out.Path] = true
		existing, ok := readIfExists(filepath.Join(outDir, filepath.FromSlash(out.Path)))
		switch {
		case !ok:
			problems = append(problems, "MISSING: "+out.Path)
		case existing != out.Content:
			problems = append(problems, "STALE: "+out.Path)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(outDir, "dashboards"))
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if !expected["dashboards/"+name] {
			problems = append(problems, "UNEXPECTED: dashboards/"+name)
		}
	}
	if len(problems) > 0 {
		for _, p := range problems {
			c.errf("%s", p)
		}
		c.errf("Run `%s observability dashboards build` to regenerate.", constants.CLIExtensionPrefix)
		return ExitFailure, nil
	}
	c.outf("dashboards and alerts are up to date")
	return ExitOK, nil
}

// initDefinitions writes the embedded slis.yaml and dashboards.yaml into dir and nothing else (OBS-036).
func initDefinitions(c IO, dir string, force bool) (int, error) {
	if dir == "" {
		return ExitUsage, usagef("--init-definitions needs a directory")
	}
	target := resolve(c.Env, dir)
	var existing []string
	for _, name := range definitionFiles {
		if _, err := os.Stat(filepath.Join(target, name)); err == nil {
			existing = append(existing, filepath.Join(dir, name))
		}
	}
	if len(existing) > 0 && !force {
		c.errf("refusing to overwrite %s; pass --force to replace", strings.Join(existing, ", "))
		return ExitFailure, nil
	}
	if err := os.MkdirAll(target, constants.DirPermPublic); err != nil {
		c.errf("build failed: %s", err)
		return ExitFailure, nil
	}
	for _, name := range definitionFiles {
		data, err := grafana.Files.ReadFile("definitions/" + name)
		if err != nil {
			c.errf("build failed: %s", err)
			return ExitFailure, nil
		}
		if err := os.WriteFile(filepath.Join(target, name), data, constants.FilePermPublic); err != nil {
			c.errf("build failed: %s", err)
			return ExitFailure, nil
		}
		c.outf("wrote %s", filepath.Join(dir, name))
	}
	return ExitOK, nil
}

// ---------------------------------------------------------------- validate

// ValidateOptions are the flags of `validate`.
type ValidateOptions struct {
	Definitions string
	JSON        bool
}

// Validate runs the parse and validate stages (spec section 5.1) and writes nothing (OBS-037).
func Validate(c IO, o ValidateOptions) (int, error) {
	fsys, err := DefinitionsFS(o.Definitions, c.Env)
	if err != nil {
		return ExitFailure, err
	}
	defs, err := LoadDefinitions(fsys)
	var issues []Issue
	if err != nil {
		var de *DefinitionError
		if errors.As(err, &de) && len(de.Issues) > 0 {
			issues = de.Issues
		} else {
			issues = []Issue{{Message: err.Error()}}
		}
	}
	if o.JSON {
		if issues == nil {
			issues = []Issue{}
		}
		data, err := json.MarshalIndent(issues, "", "  ")
		if err != nil {
			return ExitFailure, err
		}
		c.outf("%s", data)
		if len(issues) > 0 {
			return ExitFailure, nil
		}
		return ExitOK, nil
	}
	if len(issues) > 0 {
		for _, issue := range issues {
			c.errf("%s", issue)
		}
		return ExitFailure, nil
	}
	panels := 0
	for _, d := range defs.Dashboards {
		for _, s := range d.Sections {
			panels += len(s.Panels)
		}
	}
	c.outf("definitions are valid: %d SLIs, %d dashboards, %d panels", len(defs.SLIs), len(defs.Dashboards), panels)
	return ExitOK, nil
}

// ---------------------------------------------------------------- deploy

// DeployOptions are the flags of `deploy`.
type DeployOptions struct {
	URL               string
	DatasourceUID     string
	DatasourceType    string
	Folder            string
	Definitions       string
	From              string
	DryRun            bool
	Verify            bool
	AllowInsecureHTTP bool
}

// dashboardsToDeploy parses <from>/dashboards/*.json, or generates the dashboards. It fails
// before any request is made (OBS-040).
func dashboardsToDeploy(c IO, o DeployOptions) ([]ImportedDashboard, error) {
	if o.From != "" {
		dir := filepath.Join(resolve(c.Env, o.From), "dashboards")
		entries, _ := os.ReadDir(dir)
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		if len(names) == 0 {
			return nil, &DefinitionError{Issues: []Issue{{Message: filepath.Join(o.From, "dashboards") + ": no dashboards/*.json files found"}}}
		}
		var out []ImportedDashboard
		for _, name := range names {
			where := filepath.Join(o.From, "dashboards", name)
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return nil, &DefinitionError{Issues: []Issue{{Message: where + ": " + err.Error()}}}
			}
			d, err := ParseDashboard(data)
			if err != nil {
				return nil, &DefinitionError{Issues: []Issue{{Message: where + ": " + err.Error()}}}
			}
			out = append(out, d)
		}
		return out, nil
	}
	fsys, err := DefinitionsFS(o.Definitions, c.Env)
	if err != nil {
		return nil, err
	}
	defs, err := LoadDefinitions(fsys)
	if err != nil {
		return nil, err
	}
	outputs, err := defs.Build()
	if err != nil {
		return nil, err
	}
	var out []ImportedDashboard
	for _, o := range outputs {
		if !strings.HasPrefix(o.Path, "dashboards/") {
			continue
		}
		d, err := ParseDashboard([]byte(o.Content))
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// Deploy pushes dashboards to Grafana. The token comes from GRAFANA_TOKEN only and is never printed (OBS-038).
func Deploy(ctx context.Context, c IO, o DeployOptions) (int, error) {
	if o.From != "" && o.Definitions != "" {
		return ExitUsage, usagef("--from and --definitions cannot be combined")
	}
	if o.DryRun && o.Verify {
		return ExitUsage, usagef("--verify needs network access and cannot be combined with --dry-run")
	}
	folder := orDefault(o.Folder, DefaultFolder)
	rawURL := orDefault(o.URL, c.Env.get("GRAFANA_URL"))
	datasourceUID := orDefault(o.DatasourceUID, c.Env.get("PROM_DS_UID"))
	datasourceType := orDefault(o.DatasourceType, orDefault(c.Env.get("GRAFANA_DS_TYPE"), "prometheus"))
	token := c.Env.get("GRAFANA_TOKEN")
	if !o.DryRun {
		switch {
		case rawURL == "":
			return ExitUsage, usagef("--url (or GRAFANA_URL) is required")
		case datasourceUID == "":
			return ExitUsage, usagef("--datasource-uid (or PROM_DS_UID) is required")
		case token == "":
			return ExitUsage, usagef("GRAFANA_TOKEN is required (environment variable only)")
		}
	}
	baseURL := ""
	if rawURL != "" {
		var err error
		if baseURL, err = CheckBaseURL(rawURL, o.AllowInsecureHTTP); err != nil {
			return ExitUsage, usagef("%s", err)
		}
	}

	dashboards, err := dashboardsToDeploy(c, o)
	if err != nil {
		reportError(c, err)
		return ExitFailure, nil
	}
	if o.DryRun {
		for _, d := range dashboards {
			c.outf("%s\t%s\t%s", d.UID, d.Title, folder)
		}
		return ExitOK, nil
	}

	log.Printf("Deploying %d dashboards into folder %q at %s", len(dashboards), folder, baseURL)
	client := NewClient(baseURL, token, c.Timeout)
	folderUID, err := client.EnsureFolder(ctx, folder)
	if err != nil {
		c.errf("folder %q: %s", folder, err)
		return ExitFailure, nil
	}
	failed := 0
	for _, d := range dashboards {
		link, err := client.DeployDashboard(ctx, d, folderUID, datasourceUID, datasourceType)
		if err != nil {
			failed++
			c.outf("FAILED  %s: %s", d.Title, err)
			continue
		}
		c.outf("OK      %s -> %s", d.Title, link)
	}

	verifyErrors := 0
	if o.Verify {
		rows := client.VerifyQueries(ctx, datasourceUID, datasourceType, dashboards)
		verifyErrors = CountErrors(rows)
		c.outf("")
		for _, line := range FormatRows(rows) {
			c.outf("%s", line)
		}
		if names := client.CheckMetricNames(ctx, datasourceUID, datasourceType); names != nil {
			c.outf("\nMetric names expected by the dashboards:")
			for _, line := range names.Lines {
				c.outf("%s", line)
			}
			if len(names.Extra) > 0 {
				c.outf("\nOther gh_aw_* / gen_ai_* series in the data source (not used): %s", strings.Join(names.Extra, ", "))
			}
		}
		c.outf("\n%s", Summarize(rows))
	}
	if failed > 0 || verifyErrors > 0 {
		return ExitFailure, nil
	}
	return ExitOK, nil
}
