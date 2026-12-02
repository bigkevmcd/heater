# Heater

Heater produces a Markdown report of static Go function call sites, including a
coloured Mermaid call graph and a table sorted by incoming call-site count.

## Run

Requires Go 1.27 or newer and the dependencies in `go.mod` and `go.sum`.

```sh
go build -o heater .
./heater -output report.md /path/to/go-project
```

Options can appear before or after the project path:

```sh
./heater -output report.md /path/to/go-project
./heater /path/to/go-project --package example.com/project/service --output service.md
./heater -package 'example.com/project/service/...' -count-scope project /path/to/go-project
./heater --exported-only /path/to/go-project
```

Without `-output`, the report goes to standard output. `-package` may be
repeated; it matches an exact package name, an exact import path, or an import
path ending in `/...` for that package and its descendants. Without a filter,
all packages under the supplied directory are selected. Go's normal build tags,
`GOOS`, `GOARCH`, modules and workspace configuration determine which files load.
Both single-dash and Cobra-style double-dash long options are accepted.

`-count-scope selected` (the default) counts call sites originating in selected
packages. `-count-scope project` also counts calls from other packages under the
project directory to selected functions. The diagram shows edges between
selected functions in either mode, so project-wide counts can exceed the
visible incoming edge totals. `-tests` includes test files; tests are excluded
by default.

`--exported-only` limits the graph and function table to exported functions and
methods. Unexported functions, function literals, and package initializers are
hidden, but their calls still contribute to counts according to the caller
scope. The unresolved-call list continues to include all callers in that scope.
Without this option, all functions are shown.

## Interpretation and limitations

- Each call expression is counted once, not once per runtime execution.
  Recursive calls and mutually recursive functions make the call tree a graph.
- Named functions, methods, function literals and package-level initializers
  are represented. Function literals use their source position as a name;
  package initializers use a synthetic `<package-init>` node.
- Calls to functions and methods in the analyzed project are resolved using Go
  type information. Calls through interface dispatch or function values cannot
  generally be determined statically; they are listed separately, not guessed.
  Calls to built-ins, type conversions and external functions are not counted.
- Only packages under the supplied directory are analyzed. The tool reports
  package-loading and type-checking errors instead of producing partial counts.
- To avoid sending project dependency paths to a proxy, package loading runs
  with `GOPROXY=off` and `GOSUMDB=off`. Required dependencies must already be
  available locally. Configure or download them separately before analysis.
- A Mermaid-capable Markdown viewer is needed to render the graph.
