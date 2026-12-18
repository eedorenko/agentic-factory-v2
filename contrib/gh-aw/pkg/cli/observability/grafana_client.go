package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Minimal Grafana HTTP client for `dashboards deploy` (spec sections 8.4 and 8.5). It contacts
// only the host of the base URL, applies a request timeout, never follows redirects, and keeps
// the token out of every message it produces (OBS-038, OBS-041).

// GrafanaError is a failure talking to Grafana. Its message never contains the token.
type GrafanaError struct{ msg string }

func (e *GrafanaError) Error() string { return e.msg }

func gerrf(format string, args ...any) error {
	return &GrafanaError{msg: fmt.Sprintf(format, args...)}
}

// maxResponseBytes bounds what the client reads from Grafana.
const maxResponseBytes = 8 << 20

// DefaultTimeout is the request timeout of the client.
const DefaultTimeout = 30 * time.Second

// CheckBaseURL returns the base URL without a trailing slash, or a GrafanaError for a URL the
// command refuses: not http or https, carrying credentials, or plain http to a non-loopback host.
func CheckBaseURL(raw string, allowInsecureHTTP bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", gerrf("--url is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", gerrf("--url must be an http or https URL")
	}
	if u.User != nil {
		return "", gerrf("--url must not contain credentials")
	}
	if u.Scheme == "http" && !isLoopback(u.Hostname()) && !allowInsecureHTTP {
		return "", gerrf("refusing plain http to %s; use https or pass --allow-insecure-http", u.Host)
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/"), nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Client talks to one Grafana instance.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewClient returns a client for baseURL (already checked with CheckBaseURL). A zero timeout
// means DefaultTimeout.
func NewClient(baseURL, token string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Client{
		baseURL: baseURL,
		token:   token,
		http: &http.Client{
			Timeout: timeout,
			// A redirect could carry the token to another host (OBS-041).
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *Client) redact(text string) string {
	if c.token == "" {
		return text
	}
	return strings.ReplaceAll(text, c.token, "***")
}

var whitespace = regexp.MustCompile(`\s+`)

// api sends one request and decodes the JSON response into out when out is not nil.
func (c *Client) api(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return gerrf("%s %s: cannot encode request: %s", method, path, err)
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return gerrf("%s %s: %s", method, path, c.redact(err.Error()))
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	// Lets requests through the ngrok interstitial.
	req.Header.Set("ngrok-skip-browser-warning", "1")

	res, err := c.http.Do(req)
	if err != nil {
		reason := err.Error()
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			reason = fmt.Sprintf("timed out after %s", c.http.Timeout)
		} else {
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				reason = urlErr.Err.Error()
			}
		}
		return gerrf("%s %s: %s", method, path, c.redact(reason))
	}
	defer res.Body.Close()
	text, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		return gerrf("%s %s: cannot read response: %s", method, path, c.redact(err.Error()))
	}
	if res.StatusCode >= 300 {
		detail := "unexpected redirect (not followed)"
		if res.StatusCode >= 400 {
			detail = strings.TrimSpace(whitespace.ReplaceAllString(truncate(string(text), 200), " "))
		}
		return gerrf("%s %s -> %d: %s", method, path, res.StatusCode, c.redact(detail))
	}
	if out != nil {
		if err := json.Unmarshal(text, out); err != nil {
			return gerrf("%s %s: response is not the expected JSON", method, path)
		}
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// EnsureFolder returns the uid of the folder with the given title, creating it when absent.
func (c *Client) EnsureFolder(ctx context.Context, title string) (string, error) {
	var folders []struct {
		UID   string `json:"uid"`
		Title string `json:"title"`
	}
	if err := c.api(ctx, http.MethodGet, "/api/folders?limit=1000", nil, &folders); err != nil {
		return "", err
	}
	for _, f := range folders {
		if f.Title == title {
			return f.UID, nil
		}
	}
	var created struct {
		UID string `json:"uid"`
	}
	if err := c.api(ctx, http.MethodPost, "/api/folders", map[string]string{"title": title}, &created); err != nil {
		return "", err
	}
	return created.UID, nil
}

// withDatasource points the `ds` variable of a dashboard at the chosen data source. When
// datasourceType differs from "prometheus" it also patches the variable filter and every
// datasource reference in panels and targets so the dashboard works with that plugin type.
func withDatasource(dashboard map[string]any, datasourceUID, datasourceType string) {
	templating, _ := dashboard["templating"].(map[string]any)
	list, _ := templating["list"].([]any)
	for _, item := range list {
		v, _ := item.(map[string]any)
		if v["name"] == "ds" {
			v["current"] = map[string]any{"text": datasourceUID, "value": datasourceUID}
			if datasourceType != "prometheus" {
				v["query"] = datasourceType
			}
		}
	}
	if datasourceType != "prometheus" {
		patchDatasourceType(dashboard, datasourceType)
	}
}

// patchDatasourceType rewrites every datasource reference from "prometheus" to the given type.
func patchDatasourceType(dashboard map[string]any, dsType string) {
	for _, p := range asMapList(dashboard["panels"]) {
		patchDSRef(p, dsType)
		// Row panels contain nested panels.
		for _, nested := range asMapList(p["panels"]) {
			patchDSRef(nested, dsType)
		}
	}
}

func patchDSRef(panel map[string]any, dsType string) {
	if ds, ok := panel["datasource"].(map[string]any); ok {
		if ds["type"] == "prometheus" {
			ds["type"] = dsType
		}
	}
	for _, t := range asMapList(panel["targets"]) {
		if ds, ok := t["datasource"].(map[string]any); ok {
			if ds["type"] == "prometheus" {
				ds["type"] = dsType
			}
		}
	}
}

// ImportedDashboard is a dashboard ready to import: the parsed JSON, with its uid and title.
type ImportedDashboard struct {
	UID, Title string
	JSON       map[string]any
}

// ParseDashboard reads a Grafana dashboard JSON document and checks it has a uid, title and panels.
func ParseDashboard(data []byte) (ImportedDashboard, error) {
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return ImportedDashboard{}, fmt.Errorf("not valid JSON (%s)", err)
	}
	uid, _ := doc["uid"].(string)
	title, _ := doc["title"].(string)
	_, panels := doc["panels"].([]any)
	if uid == "" || title == "" || !panels {
		return ImportedDashboard{}, errors.New("not a Grafana dashboard (needs uid, title and panels)")
	}
	return ImportedDashboard{UID: uid, Title: title, JSON: doc}, nil
}

// DeployDashboard overwrites the dashboard by uid, so a second run with the same inputs leaves
// Grafana unchanged (OBS-039). It returns the dashboard URL.
func (c *Client) DeployDashboard(ctx context.Context, d ImportedDashboard, folderUID, datasourceUID, datasourceType string) (string, error) {
	// Round-trip through JSON so the caller's copy is never modified.
	raw, err := json.Marshal(d.JSON)
	if err != nil {
		return "", err
	}
	var copied map[string]any
	if err := json.Unmarshal(raw, &copied); err != nil {
		return "", err
	}
	withDatasource(copied, datasourceUID, datasourceType)
	body := map[string]any{
		"dashboard": copied,
		"folderUid": folderUID,
		"overwrite": true,
		"message":   "gh aw observability dashboards deploy",
	}
	if err := c.api(ctx, http.MethodPost, "/api/dashboards/db", body, nil); err != nil {
		return "", err
	}
	return c.baseURL + "/d/" + d.UID, nil
}

// ---------------------------------------------------------------- verify (section 8.5)

var (
	rangeVar         = regexp.MustCompile(`\$\{?__range\}?`)
	rateIntervalMsRe = regexp.MustCompile(`\$\{?__rate_interval_ms\}?`)
	rateIntervalRe   = regexp.MustCompile(`\$\{?__rate_interval\}?`)
	sloWindowVar     = regexp.MustCompile(`\$\{?slo_window\}?`)
	priceVar         = regexp.MustCompile(`\$\{?price_[a-z_]+\}?`)
	filterVar        = regexp.MustCompile(`\$\{?(workflow|job|engine|model|result)\}?`)
)

// substituteVariables replaces dashboard variables so a query can run outside the dashboard.
func substituteVariables(expr string) string {
	expr = rangeVar.ReplaceAllString(expr, "7d")
	// Replace $__rate_interval_ms (300000) before $__rate_interval (5m) so the _ms
	// suffix is not consumed by the shorter pattern.
	expr = rateIntervalMsRe.ReplaceAllString(expr, "300000")
	expr = rateIntervalRe.ReplaceAllString(expr, "5m")
	expr = sloWindowVar.ReplaceAllString(expr, "7d")
	expr = priceVar.ReplaceAllString(expr, "0")
	return filterVar.ReplaceAllString(expr, ".*")
}

// Query result statuses.
const (
	StatusOK     = "OK"
	StatusNoData = "NO DATA"
	StatusError  = "ERROR"
)

// QueryRow is the outcome of one panel or variable query.
type QueryRow struct {
	Dashboard, Panel, Tier, Status, Detail string
}

func (c *Client) runQuery(ctx context.Context, datasourceUID, datasourceType, expr string) (status, detail string) {
	now := time.Now().UnixMilli()
	body := map[string]any{
		"from": fmt.Sprint(now - 7*24*3600*1000),
		"to":   fmt.Sprint(now),
		"queries": []any{map[string]any{
			"refId":         "A",
			"datasource":    map[string]any{"type": datasourceType, "uid": datasourceUID},
			"expr":          substituteVariables(expr),
			"instant":       true,
			"range":         false,
			"intervalMs":    60000,
			"maxDataPoints": 100,
		}},
	}
	var res struct {
		Results map[string]struct {
			Error  any `json:"error"`
			Frames []struct {
				Data struct {
					Values [][]any `json:"values"`
				} `json:"data"`
			} `json:"frames"`
		} `json:"results"`
	}
	if err := c.api(ctx, http.MethodPost, "/api/ds/query", body, &res); err != nil {
		return StatusError, err.Error()
	}
	r := res.Results["A"]
	if r.Error != nil {
		return StatusError, truncate(fmt.Sprint(r.Error), 200)
	}
	rows := 0
	for _, f := range r.Frames {
		if len(f.Data.Values) > 0 {
			rows += len(f.Data.Values[0])
		}
	}
	if rows > 0 {
		return StatusOK, fmt.Sprintf("%d series", len(r.Frames))
	}
	return StatusNoData, ""
}

var labelValuesPattern = regexp.MustCompile(`label_values\((\{[^}]*\}|[^,]+(?:\{[^}]*\})?),\s*("?[a-z_.\-]+"?)\)`)

func asMapList(v any) []map[string]any {
	items, _ := v.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// VerifyQueries runs every variable and panel query of the dashboards and returns one row per query.
func (c *Client) VerifyQueries(ctx context.Context, datasourceUID, datasourceType string, dashboards []ImportedDashboard) []QueryRow {
	var rows []QueryRow
	for _, d := range dashboards {
		templating, _ := d.JSON["templating"].(map[string]any)
		for _, v := range asMapList(templating["list"]) {
			if v["type"] != "query" {
				continue
			}
			definition, _ := v["definition"].(string)
			row := QueryRow{Dashboard: d.Title, Panel: fmt.Sprintf("variable $%v", v["name"]), Tier: "-"}
			if m := labelValuesPattern.FindStringSubmatch(definition); m != nil {
				row.Status, row.Detail = c.runQuery(ctx, datasourceUID, datasourceType, fmt.Sprintf("count by (%s) (%s)", m[2], m[1]))
			} else {
				row.Status, row.Detail = StatusError, "cannot parse "+definition
			}
			rows = append(rows, row)
		}
		var panels []map[string]any
		for _, p := range asMapList(d.JSON["panels"]) {
			if p["type"] == "row" {
				panels = append(panels, asMapList(p["panels"])...)
			} else {
				panels = append(panels, p)
			}
		}
		for _, p := range panels {
			description, _ := p["description"].(string)
			tier := "A"
			if strings.Contains(description, "Tier B") {
				tier = "B"
			}
			title, _ := p["title"].(string)
			targets := asMapList(p["targets"])
			for _, t := range targets {
				expr, _ := t["expr"].(string)
				name := title
				if len(targets) > 1 {
					name += fmt.Sprintf(" [%v]", t["refId"])
				}
				row := QueryRow{Dashboard: d.Title, Panel: name, Tier: tier}
				row.Status, row.Detail = c.runQuery(ctx, datasourceUID, datasourceType, expr)
				rows = append(rows, row)
			}
		}
	}
	return rows
}

// FormatRows renders the verification table.
func FormatRows(rows []QueryRow) []string {
	lines := []string{"Status   Tier  Dashboard / Panel"}
	for _, r := range rows {
		line := fmt.Sprintf("%-8s %-5s %s / %s", r.Status, r.Tier, r.Dashboard, r.Panel)
		if r.Detail != "" {
			line += " - " + r.Detail
		}
		if r.Status == StatusNoData && r.Tier == "B" {
			line += " (expected: Tier B)"
		}
		lines = append(lines, line)
	}
	return lines
}

// Summarize counts the statuses of the rows.
func Summarize(rows []QueryRow) string {
	var ok, noData, failed int
	for _, r := range rows {
		switch r.Status {
		case StatusOK:
			ok++
		case StatusNoData:
			noData++
		default:
			failed++
		}
	}
	return fmt.Sprintf("Summary: %d OK, %d NO DATA, %d ERROR", ok, noData, failed)
}

// CountErrors returns the number of rows with status ERROR.
func CountErrors(rows []QueryRow) int {
	n := 0
	for _, r := range rows {
		if r.Status == StatusError {
			n++
		}
	}
	return n
}

// MetricNameCheck is the outcome of comparing the metric names of Appendix A.1 with the data source.
type MetricNameCheck struct {
	Lines []string
	Extra []string
}

var metricPrefix = regexp.MustCompile(`^(gh_aw[._]|gen_ai[._])`)

// queryMetricNames sends a PromQL query through /api/ds/query to list metric names matching
// the gh_aw_* and gen_ai_* prefixes. It returns nil on any error (graceful degradation).
func (c *Client) queryMetricNames(ctx context.Context, datasourceUID, datasourceType string) []string {
	now := time.Now().UnixMilli()
	body := map[string]any{
		"from": fmt.Sprint(now - 7*24*3600*1000),
		"to":   fmt.Sprint(now),
		"queries": []any{map[string]any{
			"refId":         "A",
			"datasource":    map[string]any{"type": datasourceType, "uid": datasourceUID},
			"expr":          `count by(__name__) ({__name__=~"gh_aw_.*|gen_ai_.*"})`,
			"instant":       true,
			"range":         false,
			"intervalMs":    60000,
			"maxDataPoints": 100,
		}},
	}
	var res struct {
		Results map[string]struct {
			Frames []struct {
				Schema struct {
					Fields []struct {
						Labels map[string]string `json:"labels"`
					} `json:"fields"`
				} `json:"schema"`
			} `json:"frames"`
		} `json:"results"`
	}
	if err := c.api(ctx, http.MethodPost, "/api/ds/query", body, &res); err != nil {
		return nil
	}
	var names []string
	for _, f := range res.Results["A"].Frames {
		for _, field := range f.Schema.Fields {
			if n := field.Labels["__name__"]; n != "" {
				names = append(names, n)
			}
		}
	}
	return names
}

// CheckMetricNames lists which expected metric names exist in the data source. It returns nil
// when the list cannot be read.
func (c *Client) CheckMetricNames(ctx context.Context, datasourceUID, datasourceType string) *MetricNameCheck {
	found := c.queryMetricNames(ctx, datasourceUID, datasourceType)
	if found == nil {
		return nil
	}
	present := map[string]bool{}
	for _, n := range found {
		if metricPrefix.MatchString(n) {
			present[n] = true
		}
	}
	known := map[string]bool{}
	check := &MetricNameCheck{}
	for _, m := range allMetricSeries() {
		known[m.name] = true
		state := "MISSING"
		if present[m.name] {
			state = "present"
		}
		check.Lines = append(check.Lines, fmt.Sprintf("%s  %s  %s", state, m.tier, m.name))
	}
	var extra []string
	for _, n := range found {
		if metricPrefix.MatchString(n) && !known[n] {
			extra = append(extra, n)
		}
	}
	check.Extra = extra
	return check
}
