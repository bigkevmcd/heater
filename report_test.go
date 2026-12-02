package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestRenderReport(t *testing.T) {
	low := &function{label: "example.low", location: "low.go:1:1", selected: true}
	high := &function{label: "example.high", location: "high.go:2:1", count: 3, selected: true}
	mid := &function{label: "example.mid", location: "mid.go:3:1", count: 2, selected: true}
	r := &report{dir: "/project", scope: "selected", functions: []*function{low, high, mid}, edges: map[edge]int{{high, mid}: 2},
		unresolved: []unresolvedCall{{caller: "example.high", location: "x.go:1:1", expression: "f|`x`"}}}
	text := string(renderReport(r))
	for _, expected := range []string{
		`n0["example.low<br/>0 call sites"]:::grey`,
		`n1["example.high<br/>3 call sites"]:::red`,
		`n2["example.mid<br/>2 call sites"]:::amber`,
		`n1 -->|"2"| n2`,
		"`` f\\|`x` ``",
	} {
		if !strings.Contains(text, expected) {
			t.Errorf("report missing %q", expected)
		}
	}
	if strings.Index(text, "| red |") > strings.Index(text, "| amber |") || strings.Index(text, "| amber |") > strings.Index(text, "| grey |") {
		t.Error("table is not sorted by descending count")
	}
}

func TestMarkdownCode(t *testing.T) {
	for _, tc := range []struct {
		input string
		table bool
		want  string
	}{
		{"<func@x>", true, "`<func@x>`"},
		{"`x`", true, "`` `x` ``"},
		{"a|b", true, "`a\\|b`"},
	} {
		if got := markdownCode(tc.input, tc.table); got != tc.want {
			t.Errorf("markdownCode(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestRun(t *testing.T) {
	dir := fixture(t)
	var out, errout bytes.Buffer
	if err := run([]string{"-count-scope", "bad", dir}, &out, &errout); err == nil {
		t.Error("invalid scope should fail")
	}
	if err := run([]string{"-package", "", dir}, &out, &errout); err == nil {
		t.Error("empty package filter should fail")
	}
	output := filepath.Join(t.TempDir(), "report.md")
	if err := run([]string{"-package", "core", "-output", output, dir}, &out, &errout); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "example.test/project/core.Target") || strings.Contains(string(data), "example.test/project/client.Call") {
		t.Error("output file does not reflect selected package")
	}
	out.Reset()
	if err := run([]string{dir, "--package", "core", "--count-scope", "project"}, &out, &errout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Caller scope: project") || !strings.Contains(out.String(), "| `example.test/project/core.Target` | 5 |") {
		t.Error("Cobra flags after the project path were not applied")
	}
	out.Reset()
	if err := run([]string{"--help"}, &out, &errout); err != nil || !strings.Contains(out.String(), "--package") {
		t.Errorf("help failed: %v; output: %s", err, out.String())
	}
	if err := run([]string{"--unknown", dir}, &out, &errout); err == nil {
		t.Error("unknown flag should fail")
	}
}

func TestNormalizeLegacyFlags(t *testing.T) {
	args := []string{"-output", "-tests", "-package=core", "--package", "-tests", "--", "-output"}
	got := normalizeLegacyFlags(args)
	want := []string{"--output", "-tests", "--package=core", "--package", "-tests", "--", "-output"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("arg %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestExportedOnly(t *testing.T) {
	dir := fixture(t)
	for _, tc := range []struct {
		flag, scope, count string
	}{
		{"--exported-only", "selected", "4"},
		{"-exported-only", "project", "5"},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			var out, errout bytes.Buffer
			if err := run([]string{tc.flag, "--package", "core", "--count-scope", tc.scope, dir}, &out, &errout); err != nil {
				t.Fatal(err)
			}
			text := out.String()
			graphAndTable := strings.Split(text, "## Unresolved dynamic calls")[0]
			for _, expected := range []string{
				"Functions shown: exported only",
				"| `example.test/project/core.Target` | " + tc.count + " |",
				"example.test/project/core.(A).Do",
				"example.test/project/core.(private).Public",
				` -->|"2"| `,
			} {
				if !strings.Contains(graphAndTable, expected) {
					t.Errorf("report missing %q", expected)
				}
			}
			for _, hidden := range []string{"initValue", "hiddenCaller", ".hidden", "&lt;func@", "&lt;package-init&gt;"} {
				if strings.Contains(graphAndTable, hidden) {
					t.Errorf("graph or table contains hidden function %q", hidden)
				}
			}
			if !strings.Contains(text, "example.test/project/core.hiddenCaller") {
				t.Error("unresolved calls from hidden functions should remain visible")
			}
			validEdge := regexp.MustCompile(`^    n[0-9]+ -->\|"[0-9]+"\| n[0-9]+$`)
			for _, line := range strings.Split(graphAndTable, "\n") {
				if strings.Contains(line, "-->") && !validEdge.MatchString(line) {
					t.Errorf("invalid or dangling graph edge: %q", line)
				}
			}
		})
	}

	var out, errout bytes.Buffer
	if err := run([]string{"--package", "core", dir}, &out, &errout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "example.test/project/core.initValue") {
		t.Error("default report should include non-exported functions")
	}

	r := &report{exportedOnly: true, functions: []*function{{selected: true}}}
	if text := string(renderReport(r)); !strings.Contains(text, "No exported functions in selected packages") {
		t.Error("empty exported-only report should explain why no functions are shown")
	}
}
