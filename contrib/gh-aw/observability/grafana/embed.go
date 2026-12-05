// Package grafana embeds the default definition set and the JSON Schemas of
// `gh aw observability dashboards` (specs/grafana-dashboards-spec.md, sections 4 and 8).
// The files stay where operators and editors expect them, so the embedded copies can never
// drift from the published ones.
package grafana

import "embed"

// Files holds definitions/slis.yaml, definitions/dashboards.yaml and the two schemas.
//
//go:embed definitions/slis.yaml definitions/dashboards.yaml schemas/slis.schema.json schemas/dashboards.schema.json
var Files embed.FS
