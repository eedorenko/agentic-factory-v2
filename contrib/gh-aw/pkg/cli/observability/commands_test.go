//go:build !integration

package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/github/gh-aw/observability/grafana"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testToken = "secret-token-123"

type recordedRequest struct {
	Method, URL, Auth, Body string
}

// fakeGrafana stands in for Grafana and records every request (no real Grafana is needed).
type fakeGrafana struct {
	server     *httptest.Server
	mu         sync.Mutex
	requests   []recordedRequest
	folders    []map[string]string
	dashboards map[string]map[string]any
	folderOf   map[string]string
	failUID    string
	hostile    bool
}

func newFakeGrafana(t *testing.T, failUID string, hostile bool) *fakeGrafana {
	t.Helper()
	g := &fakeGrafana{dashboards: map[string]map[string]any{}, folderOf: map[string]string{}, failUID: failUID, hostile: hostile}
	g.server = httptest.NewServer(http.HandlerFunc(g.handle))
	t.Cleanup(g.server.Close)
	return g
}

func (g *fakeGrafana) send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (g *fakeGrafana) handle(w http.ResponseWriter, r *http.Request) {
	buf := new(bytes.Buffer)
	_, _ = buf.ReadFrom(r.Body)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, recordedRequest{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), buf.String()})
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		g.send(w, http.StatusUnauthorized, map[string]string{"message": "unauthorized"})
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/folders") && r.Method == http.MethodGet:
		out := make([]map[string]string, 0, len(g.folders))
		out = append(out, g.folders...)
		g.send(w, http.StatusOK, out)
	case r.URL.Path == "/api/folders" && r.Method == http.MethodPost:
		var body map[string]string
		_ = json.Unmarshal(buf.Bytes(), &body)
		f := map[string]string{"uid": "f" + string(rune('1'+len(g.folders))), "title": body["title"]}
		g.folders = append(g.folders, f)
		g.send(w, http.StatusOK, f)
	case r.URL.Path == "/api/dashboards/db":
		var body struct {
			Dashboard map[string]any `json:"dashboard"`
			FolderUID string         `json:"folderUid"`
			Overwrite bool           `json:"overwrite"`
		}
		_ = json.Unmarshal(buf.Bytes(), &body)
		uid, _ := body.Dashboard["uid"].(string)
		if uid == g.failUID {
			message := "boom"
			if g.hostile {
				message = "bad token " + testToken
			}
			g.send(w, http.StatusInternalServerError, map[string]string{"message": message})
			return
		}
		g.dashboards[uid] = body.Dashboard
		g.folderOf[uid] = body.FolderUID
		g.send(w, http.StatusOK, map[string]string{"status": "success", "uid": uid})
	case r.URL.Path == "/api/ds/query":
		var body struct {
			Queries []map[string]any `json:"queries"`
		}
		_ = json.Unmarshal(buf.Bytes(), &body)
		expr, _ := body.Queries[0]["expr"].(string)
		switch {
		case strings.Contains(expr, `__name__=~`):
			g.send(w, http.StatusOK, map[string]any{"results": map[string]any{"A": map[string]any{
				"frames": []any{map[string]any{
					"schema": map[string]any{"fields": []any{
						map[string]any{"name": "Value", "labels": map[string]any{"__name__": "gh_aw.job.duration"}},
					}},
					"data": map[string]any{"values": []any{[]any{1}}},
				}},
			}}})
		case strings.Contains(expr, "gh_aw.otlp.export.failures"):
			g.send(w, http.StatusOK, map[string]any{"results": map[string]any{"A": map[string]any{"error": "parse error"}}})
		case strings.Contains(expr, "gh_aw.ai.credits.usage"):
			g.send(w, http.StatusOK, map[string]any{"results": map[string]any{"A": map[string]any{"frames": []any{}}}})
		default:
			g.send(w, http.StatusOK, map[string]any{"results": map[string]any{"A": map[string]any{"frames": []any{map[string]any{"data": map[string]any{"values": []any{[]any{1}}}}}}}})
		}
	default:
		g.send(w, http.StatusNotFound, map[string]string{"message": "not found"})
	}
}

func (g *fakeGrafana) count(pred func(recordedRequest) bool) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, r := range g.requests {
		if pred(r) {
			n++
		}
	}
	return n
}

type result struct {
	code     int
	out, err string
}

func testIO(t *testing.T, env map[string]string) (IO, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errBuf bytes.Buffer
	return IO{
		Stdout: &out, Stderr: &errBuf,
		Env:     Env{Lookup: func(k string) string { return env[k] }, Cwd: t.TempDir()},
		Timeout: 2 * time.Second,
	}, &out, &errBuf
}

func runBuild(t *testing.T, o BuildOptions) result {
	t.Helper()
	c, out, errBuf := testIO(t, nil)
	code, err := Build(c, o)
	return finish(code, err, out, errBuf)
}

func runValidate(t *testing.T, o ValidateOptions) result {
	t.Helper()
	c, out, errBuf := testIO(t, nil)
	code, err := Validate(c, o)
	return finish(code, err, out, errBuf)
}

func runDeploy(t *testing.T, env map[string]string, o DeployOptions) result {
	t.Helper()
	c, out, errBuf := testIO(t, env)
	code, err := Deploy(context.Background(), c, o)
	return finish(code, err, out, errBuf)
}

// finish maps a usage error to exit code 2, as the command layer does.
func finish(code int, err error, out, errBuf *bytes.Buffer) result {
	if err != nil {
		var usage *UsageError
		if asUsage(err, &usage) {
			code = ExitUsage
		} else if code == ExitOK {
			code = ExitFailure
		}
		errBuf.WriteString(err.Error() + "\n")
	}
	return result{code, out.String(), errBuf.String()}
}

func asUsage(err error, target **UsageError) bool {
	u, ok := err.(*UsageError) //nolint:errorlint // UsageError is never wrapped
	if ok {
		*target = u
	}
	return ok
}

// customDefinitions copies the embedded definitions to a temp directory with one edit.
func customDefinitions(t *testing.T, file, from, to string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range definitionFiles {
		data, err := grafana.Files.ReadFile("definitions/" + name)
		require.NoError(t, err)
		text := string(data)
		if name == file {
			require.Contains(t, text, from)
			text = strings.Replace(text, from, to, 1)
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	return dir
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		rel, _ := filepath.Rel(dir, path)
		files[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	return files
}

func badDefinitions(t *testing.T) string {
	return customDefinitions(t, definitionsFile, "dir: max", "dir: up")
}

// ---------------------------------------------------------------- build (T-OBS-031 to 035)

func TestBuildExitCodesAreZeroOnSuccessOneOnFailureTwoOnUsageError(t *testing.T) {
	t.Parallel()

	assert.Equal(t, ExitOK, runValidate(t, ValidateOptions{}).code)
	assert.Equal(t, ExitFailure, runValidate(t, ValidateOptions{Definitions: badDefinitions(t)}).code)
	assert.Equal(t, ExitFailure, runBuild(t, BuildOptions{Definitions: badDefinitions(t), Output: t.TempDir()}).code)
	assert.Equal(t, ExitUsage, runBuild(t, BuildOptions{Force: true}).code)
	assert.Equal(t, ExitFailure, runValidate(t, ValidateOptions{Definitions: filepath.Join(t.TempDir(), "missing")}).code)
}

func TestEverySubcommandAcceptsDefinitionsAndTheDefaultIsTheEmbeddedSet(t *testing.T) {
	t.Parallel()

	dir := customDefinitions(t, definitionsFile, "unit: percentunit", "unit: percentunit")
	assert.Equal(t, ExitOK, runValidate(t, ValidateOptions{Definitions: dir}).code)
	assert.Equal(t, ExitOK, runBuild(t, BuildOptions{Definitions: dir, Output: t.TempDir()}).code)
	assert.Equal(t, ExitOK, runDeploy(t, nil, DeployOptions{Definitions: dir, DryRun: true}).code)
	embedded := runDeploy(t, nil, DeployOptions{DryRun: true})
	assert.Len(t, strings.Split(strings.TrimSpace(embedded.out), "\n"), 7)
}

func TestBuildOutputEqualsTheCommittedGoldenFilesAndCheckAgrees(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	require.Equal(t, ExitOK, runBuild(t, BuildOptions{Output: out}).code)
	assert.Equal(t, snapshot(t, goldenSubset(t)), snapshot(t, out))

	golden, err := filepath.Abs(goldenDir)
	require.NoError(t, err)
	check := runBuild(t, BuildOptions{Check: true, Output: golden})
	assert.Equal(t, ExitOK, check.code, check.err)
}

func TestBuildDefaultOutputIsResolvedAgainstTheWorkingDirectory(t *testing.T) {
	t.Parallel()

	c, _, errBuf := testIO(t, nil)
	code, err := Build(c, BuildOptions{})
	require.NoError(t, err)
	require.Equal(t, ExitOK, code, errBuf.String())
	assert.FileExists(t, filepath.Join(c.Env.Cwd, "observability", "grafana", "alerts", "alerts.rules.yml"))
}

// goldenSubset is a directory holding only the generated part of the golden tree.
func goldenSubset(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, rel := range []string{"alerts/alerts.rules.yml"} {
		data, err := os.ReadFile(filepath.Join(goldenDir, filepath.FromSlash(rel)))
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, rel), data, 0o600))
	}
	entries, err := os.ReadDir(filepath.Join(goldenDir, "dashboards"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dashboards"), 0o750))
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(goldenDir, "dashboards", e.Name()))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "dashboards", e.Name()), data, 0o600))
	}
	return dir
}

func TestBuildValidatesBeforeWritingAndWritesNothingOnFailure(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	r := runBuild(t, BuildOptions{Definitions: badDefinitions(t), Output: out})
	assert.Equal(t, ExitFailure, r.code)
	assert.Empty(t, snapshot(t, out))
}

func TestBuildWritesOnlyItsOwnFilesAndDeletesNothing(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(out, "dashboards"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(out, "dashboards", "mine.json"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(out, "notes.txt"), []byte("keep"), 0o600))
	require.Equal(t, ExitOK, runBuild(t, BuildOptions{Output: out}).code)
	files := snapshot(t, out)
	assert.Equal(t, "{}", files["dashboards/mine.json"])
	assert.Equal(t, "keep", files["notes.txt"])

	before := snapshot(t, out)
	check := runBuild(t, BuildOptions{Check: true, Output: out})
	assert.Equal(t, ExitFailure, check.code)
	assert.Contains(t, check.err, "UNEXPECTED: dashboards/mine.json")
	assert.Equal(t, before, snapshot(t, out), "--check writes nothing")

	empty := t.TempDir()
	missing := runBuild(t, BuildOptions{Check: true, Output: empty})
	assert.Equal(t, ExitFailure, missing.code)
	assert.Contains(t, missing.err, "MISSING: dashboards/gh-aw-slo-overview.json")
	assert.Empty(t, snapshot(t, empty))
}

func TestBuildCheckReportsAStaleFile(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	require.Equal(t, ExitOK, runBuild(t, BuildOptions{Output: out}).code)
	file := filepath.Join(out, "alerts", "alerts.rules.yml")
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(file, append(data, []byte("# edited\n")...), 0o600))
	check := runBuild(t, BuildOptions{Check: true, Output: out})
	assert.Equal(t, ExitFailure, check.code)
	assert.Contains(t, check.err, "STALE: alerts/alerts.rules.yml")
}

func TestInitDefinitionsWritesOnlyTwoFilesAndNeverOverwritesWithoutForce(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "defs")
	require.Equal(t, ExitOK, runBuild(t, BuildOptions{InitRequested: true, InitDefinitions: dir}).code)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	assert.Equal(t, []string{"dashboards.yaml", "slis.yaml"}, names)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "slis.yaml"), []byte("mine"), 0o600))
	assert.Equal(t, ExitFailure, runBuild(t, BuildOptions{InitRequested: true, InitDefinitions: dir}).code)
	got, err := os.ReadFile(filepath.Join(dir, "slis.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "mine", string(got))

	require.Equal(t, ExitOK, runBuild(t, BuildOptions{InitRequested: true, InitDefinitions: dir, Force: true}).code)
	want, err := grafana.Files.ReadFile("definitions/slis.yaml")
	require.NoError(t, err)
	got, err = os.ReadFile(filepath.Join(dir, "slis.yaml"))
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))

	assert.Equal(t, ExitUsage, runBuild(t, BuildOptions{InitRequested: true, InitDefinitions: dir, Check: true}).code)
}

// ---------------------------------------------------------------- validate (T-OBS-036)

func TestValidateIsReadOnlyPrintsASummaryAndReportsEverySchemaErrorInBothFiles(t *testing.T) {
	t.Parallel()

	ok := runValidate(t, ValidateOptions{})
	assert.Equal(t, ExitOK, ok.code)
	assert.Contains(t, ok.out, "15 SLIs, 7 dashboards, 48 panels")

	dir := badDefinitions(t)
	path := filepath.Join(dir, dashboardsFile)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(data), "tier: glance", "tier: nope", 1)), 0o600))
	before := snapshot(t, dir)

	bad := runValidate(t, ValidateOptions{Definitions: dir})
	assert.Equal(t, ExitFailure, bad.code)
	assert.Regexp(t, `(?m)^slis\.yaml: .+slis\.schema\.json`, bad.err)
	assert.Regexp(t, `(?m)^dashboards\.yaml: .+dashboards\.schema\.json`, bad.err)
	assert.Equal(t, before, snapshot(t, dir), "validate wrote nothing")

	asJSON := runValidate(t, ValidateOptions{Definitions: dir, JSON: true})
	assert.Equal(t, ExitFailure, asJSON.code)
	var issues []map[string]string
	require.NoError(t, json.Unmarshal([]byte(asJSON.out), &issues))
	assert.GreaterOrEqual(t, len(issues), 2)
	for _, i := range issues {
		assert.Len(t, i, 3)
		assert.Contains(t, i, "file")
		assert.Contains(t, i, "path")
		assert.Contains(t, i, "message")
	}
	var none []any
	require.NoError(t, json.Unmarshal([]byte(runValidate(t, ValidateOptions{JSON: true}).out), &none))
	assert.Empty(t, none)
}

func TestValidateRejectsCrossFieldErrorsWithFileAndLocation(t *testing.T) {
	t.Parallel()

	dir := customDefinitions(t, definitionsFile, `expr: "{{quantile 0.95 job=agent}}"`, `expr: "{{wat}}"`)
	r := runValidate(t, ValidateOptions{Definitions: dir})
	assert.Equal(t, ExitFailure, r.code)
	assert.Regexp(t, `(?m)^slis\.yaml: .*unknown template function "wat"`, r.err)

	missing := runValidate(t, ValidateOptions{Definitions: t.TempDir()})
	assert.Equal(t, ExitFailure, missing.code)
	assert.Regexp(t, `(?m)^slis\.yaml: .*cannot read`, missing.err)
}

// ---------------------------------------------------------------- deploy (T-OBS-037 to 042)

func deployEnv() map[string]string { return map[string]string{"GRAFANA_TOKEN": testToken} }

func TestDeployDryRunListsUIDTitleAndFolderAndMakesNoRequest(t *testing.T) {
	t.Parallel()

	g := newFakeGrafana(t, "", false)
	r := runDeploy(t, deployEnv(), DeployOptions{URL: g.server.URL, DatasourceUID: "prom", Folder: "Ops", DryRun: true})
	assert.Equal(t, ExitOK, r.code)
	assert.Contains(t, r.out, "gh-aw-slo-overview\tgh-aw / SLO Overview\tOps\n")
	assert.Zero(t, g.count(func(recordedRequest) bool { return true }))
}

func TestDeployCreatesTheFolderDeploysEveryDashboardAndIsIdempotent(t *testing.T) {
	t.Parallel()

	g := newFakeGrafana(t, "", false)
	o := DeployOptions{URL: g.server.URL, DatasourceUID: "prom-uid"}
	first := runDeploy(t, deployEnv(), o)
	require.Equal(t, ExitOK, first.code, first.err+first.out)
	assert.Len(t, g.dashboards, 7)
	require.Len(t, g.folders, 1)
	assert.Equal(t, "gh-aw", g.folders[0]["title"])
	for uid, dash := range g.dashboards {
		assert.Equal(t, "f1", g.folderOf[uid])
		templating, _ := dash["templating"].(map[string]any)
		for _, v := range asMapList(templating["list"]) {
			if v["name"] == "ds" {
				assert.Equal(t, map[string]any{"text": "prom-uid", "value": "prom-uid"}, v["current"])
			}
		}
	}
	assert.Len(t, strings.Split(strings.TrimSpace(first.out), "\n"), 7, "one result line per dashboard")
	assert.Contains(t, first.out, "gh-aw / SLO Overview -> "+g.server.URL+"/d/gh-aw-slo-overview")

	before, err := json.Marshal(g.dashboards)
	require.NoError(t, err)
	second := runDeploy(t, deployEnv(), o)
	assert.Equal(t, ExitOK, second.code)
	after, err := json.Marshal(g.dashboards)
	require.NoError(t, err)
	assert.JSONEq(t, string(before), string(after))
	assert.Len(t, g.folders, 1, "the folder is reused")
	writes := g.count(func(r recordedRequest) bool {
		return r.Method != http.MethodGet && r.URL != "/api/folders" && r.URL != "/api/dashboards/db"
	})
	assert.Zero(t, writes, "only the folder and dashboards are written")
	overwrites := g.count(func(r recordedRequest) bool {
		return r.URL == "/api/dashboards/db" && strings.Contains(r.Body, `"overwrite":true`)
	})
	assert.Equal(t, 14, overwrites)
}

func TestDeployReadsGrafanaTokenFromTheEnvironmentOnlyAndNeverPrintsIt(t *testing.T) {
	t.Parallel()

	g := newFakeGrafana(t, "gh-aw-slo-cost", true)
	noToken := runDeploy(t, nil, DeployOptions{URL: g.server.URL, DatasourceUID: "p"})
	assert.Equal(t, ExitUsage, noToken.code)
	assert.Zero(t, g.count(func(recordedRequest) bool { return true }))

	failing := runDeploy(t, deployEnv(), DeployOptions{URL: g.server.URL, DatasourceUID: "p"})
	assert.Equal(t, ExitFailure, failing.code)
	for _, text := range []string{failing.out, failing.err, noToken.err} {
		assert.NotContains(t, text, testToken, "token leaked")
		assert.NotRegexp(t, `(?i)authorization|bearer`, text, "Authorization header leaked")
	}
	assert.Regexp(t, `FAILED +gh-aw / SLO Cost efficiency`, failing.out)
}

func TestDeployValidatesAndBuildsBeforeTheFirstRequest(t *testing.T) {
	t.Parallel()

	g := newFakeGrafana(t, "", false)
	bad := runDeploy(t, deployEnv(), DeployOptions{URL: g.server.URL, DatasourceUID: "p", Definitions: badDefinitions(t)})
	assert.Equal(t, ExitFailure, bad.code)
	emptyFrom := runDeploy(t, deployEnv(), DeployOptions{URL: g.server.URL, DatasourceUID: "p", From: t.TempDir()})
	assert.Equal(t, ExitFailure, emptyFrom.code)

	from := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(from, "dashboards"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(from, "dashboards", "x.json"), []byte("{not json"), 0o600))
	notJSON := runDeploy(t, deployEnv(), DeployOptions{URL: g.server.URL, DatasourceUID: "p", From: from})
	assert.Equal(t, ExitFailure, notJSON.code)
	assert.Contains(t, notJSON.err, "x.json: not valid JSON")
	assert.Zero(t, g.count(func(recordedRequest) bool { return true }))
}

func TestDeployFromDeploysTheJSONFilesOfADirectory(t *testing.T) {
	t.Parallel()

	g := newFakeGrafana(t, "", false)
	from := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(from, "dashboards"), 0o750))
	data, err := os.ReadFile(filepath.Join(goldenDir, "dashboards", "gh-aw-slo-overview.json"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(from, "dashboards", "gh-aw-slo-overview.json"), data, 0o600))

	r := runDeploy(t, deployEnv(), DeployOptions{URL: g.server.URL, DatasourceUID: "p", From: from})
	assert.Equal(t, ExitOK, r.code, r.err)
	assert.Len(t, g.dashboards, 1)
	both := runDeploy(t, nil, DeployOptions{From: from, Definitions: from, DryRun: true})
	assert.Equal(t, ExitUsage, both.code)
}

func TestDeployContactsOnlyTheURLHostRefusesPlainHTTPAndAttemptsEveryDashboard(t *testing.T) {
	t.Parallel()

	refused := runDeploy(t, deployEnv(), DeployOptions{URL: "http://grafana.example.com", DatasourceUID: "p"})
	assert.Equal(t, ExitUsage, refused.code)
	assert.Contains(t, refused.err, "allow-insecure-http")
	assert.Equal(t, ExitUsage, runDeploy(t, deployEnv(), DeployOptions{URL: "ftp://x", DatasourceUID: "p"}).code)
	assert.Equal(t, ExitUsage, runDeploy(t, deployEnv(), DeployOptions{URL: "https://user:pw@x", DatasourceUID: "p"}).code)

	g := newFakeGrafana(t, "gh-aw-slo-availability", false)
	r := runDeploy(t, deployEnv(), DeployOptions{URL: g.server.URL, DatasourceUID: "p"})
	assert.Equal(t, ExitFailure, r.code, "exit 1 if any dashboard failed")
	assert.Len(t, g.dashboards, 6, "the other dashboards were still attempted")
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	assert.Len(t, lines, 7)
	failed := 0
	for _, l := range lines {
		if strings.HasPrefix(l, "FAILED") {
			failed++
		}
	}
	assert.Equal(t, 1, failed)
	assert.Zero(t, g.count(func(r recordedRequest) bool { return !strings.HasPrefix(r.URL, "/api/") }), "only the Grafana API is contacted")
}

func TestDeployAppliesARequestTimeout(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})
	c, _, errBuf := testIO(t, deployEnv())
	c.Timeout = 300 * time.Millisecond
	started := time.Now()
	code, err := Deploy(context.Background(), c, DeployOptions{URL: server.URL, DatasourceUID: "p"})
	require.NoError(t, err)
	assert.Equal(t, ExitFailure, code)
	assert.Contains(t, errBuf.String(), "timed out")
	assert.Less(t, time.Since(started), 10*time.Second)
}

func TestDeployDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()

	other := newFakeGrafana(t, "", false)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.server.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(redirector.Close)
	r := runDeploy(t, deployEnv(), DeployOptions{URL: redirector.URL, DatasourceUID: "p"})
	assert.Equal(t, ExitFailure, r.code)
	assert.Contains(t, r.err, "unexpected redirect")
	assert.Zero(t, other.count(func(recordedRequest) bool { return true }), "the redirect target was never contacted")
}

func TestDeployVerifyExitsOneOnAQueryErrorAndNotOnNoData(t *testing.T) {
	t.Parallel()

	g := newFakeGrafana(t, "", false)
	r := runDeploy(t, deployEnv(), DeployOptions{URL: g.server.URL, DatasourceUID: "p", Verify: true})
	assert.Equal(t, ExitFailure, r.code)
	assert.Regexp(t, `(?im)^ERROR .*telemetry`, r.out)
	assert.Regexp(t, `NO DATA +B .*\(expected: Tier B\)`, r.out)
	assert.Regexp(t, `Summary: \d+ OK, \d+ NO DATA, [1-9]\d* ERROR`, r.out)
	assert.Regexp(t, `present +A +gh_aw\.job\.duration`, r.out)
	extra := g.count(func(q recordedRequest) bool {
		return q.Method != http.MethodGet && q.URL != "/api/ds/query" && q.URL != "/api/folders" && q.URL != "/api/dashboards/db"
	})
	assert.Zero(t, extra, "verify writes nothing beyond the deploy")

	assert.Equal(t, ExitUsage, runDeploy(t, nil, DeployOptions{DryRun: true, Verify: true}).code)
}

func TestDeployDatasourceTypePatchesPanelsAndTemplating(t *testing.T) {
	t.Parallel()

	g := newFakeGrafana(t, "", false)
	o := DeployOptions{URL: g.server.URL, DatasourceUID: "azure-prom", DatasourceType: "grafana-azureprometheus-datasource"}
	r := runDeploy(t, deployEnv(), o)
	require.Equal(t, ExitOK, r.code, r.err+r.out)

	for uid, dash := range g.dashboards {
		// The $ds variable query should be patched.
		templating, _ := dash["templating"].(map[string]any)
		for _, v := range asMapList(templating["list"]) {
			if v["name"] == "ds" {
				assert.Equal(t, "grafana-azureprometheus-datasource", v["query"], "dashboard %s: $ds variable query", uid)
			}
		}
		// Every panel and target datasource type should be patched.
		for _, p := range asMapList(dash["panels"]) {
			panels := []map[string]any{p}
			if p["type"] == "row" {
				panels = asMapList(p["panels"])
			}
			for _, panel := range panels {
				if ds, ok := panel["datasource"].(map[string]any); ok {
					assert.Equal(t, "grafana-azureprometheus-datasource", ds["type"], "dashboard %s panel %v: datasource type", uid, panel["title"])
				}
				for _, tgt := range asMapList(panel["targets"]) {
					if ds, ok := tgt["datasource"].(map[string]any); ok {
						assert.Equal(t, "grafana-azureprometheus-datasource", ds["type"], "dashboard %s panel %v target: datasource type", uid, panel["title"])
					}
				}
			}
		}
	}
}

func TestCheckBaseURL(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"http://localhost:3000/":              "http://localhost:3000",
		"http://127.0.0.1:3000":               "http://127.0.0.1:3000",
		"http://[::1]:3000":                   "http://[::1]:3000",
		"https://grafana.example.com/grafana": "https://grafana.example.com/grafana",
	} {
		got, err := CheckBaseURL(in, false)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "not a url", "ftp://x", "http://grafana.example.com", "https://u:p@x.example.com"} {
		_, err := CheckBaseURL(in, false)
		assert.Error(t, err, in)
	}
	_, err := CheckBaseURL("http://grafana.example.com", true)
	assert.NoError(t, err)
}

func TestSubstituteVariables(t *testing.T) {
	t.Parallel()

	got := substituteVariables(`increase(m{a=~"$workflow",b=~"${job}"}[$slo_window]) * ($price_in - $price_cache_read) / $__range + rate(x[$__rate_interval])`)
	assert.Equal(t, `increase(m{a=~".*",b=~".*"}[7d]) * (0 - 0) / 7d + rate(x[5m])`, got)
	gotMs := substituteVariables(`sum_over_time(x[$__rate_interval]) * 1000 / $__rate_interval_ms`)
	assert.Equal(t, `sum_over_time(x[5m]) * 1000 / 300000`, gotMs)
}
