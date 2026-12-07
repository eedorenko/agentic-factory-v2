---
"gh-aw": patch
---

Added the experimental `gh aw observability dashboards extract` command, the reverse of `build`: it turns Grafana dashboard JSON (one file, or a directory) back into `slis.yaml` and `dashboards.yaml`, so a dashboard edited in the Grafana UI can be captured in source control. PromQL is written as literal targets; its limits are listed in `--help`. Dashboard panels gain an optional `sort` field.
