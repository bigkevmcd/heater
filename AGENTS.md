# Agent guidance

## Project

Heater analyzes Go projects and generates a Markdown report with a Mermaid call
graph and a table of static call-site counts. See `README.md` for usage and
limitations.

- `main.go` defines the Cobra CLI and handles report output.
- `analysis.go` loads and type-checks packages, discovers functions, and
  resolves call sites.
- `report.go` renders the graph, sorted table, and unresolved calls.
- `analysis_test.go` and `report_test.go` cover analysis and output behavior.

## Working conventions

- Preserve the distinction between selected-package and project-wide caller
  scopes. Graph edges remain limited to selected functions in both modes.
- Count static call expressions, not runtime executions. Do not guess targets
  for interface dispatch or function-value calls; report them as unresolved.
- Exclude test files unless `-tests` is enabled. Avoid duplicate production
  functions when processing test package variants.
- Keep project package loading offline (`GOPROXY=off` and `GOSUMDB=off`) to
  avoid disclosing analyzed dependency paths to a proxy. Surface load and
  type-check errors instead of emitting incomplete reports.
- Update `README.md` when changing CLI behavior or analysis limitations.
- Format Go changes with `gofmt` and add focused tests for behavior changes.

## Verification

Run from this directory:

```sh
GOPROXY=off GOSUMDB=off go test ./...
GOPROXY=off GOSUMDB=off go build ./...
```
