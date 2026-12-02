package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.test/project\n\ngo 1.24\n",
		"core/core.go": `package core
import "fmt"
type A struct{}
type B struct{}
type private struct{}
type Doer interface{ Do() }
type Embedded struct{ Doer }
func (A) Do() {}
func (B) Do() {}
func (A) hidden() {}
func (private) Public() {}
func Target() {}
func Generic[T any](v T) {}
func Recurse() { Recurse() }
func hiddenCaller(fn func()) { fn() }
var Value = initValue()
func initValue() int { Target(); return 1 }
func Run(i interface{ Do() }, fn func()) {
	Target(); Target()
	A{}.Do(); B{}.Do()
	Generic[int](1)
	func() { Target() }()
	i.Do()
	Embedded{}.Do()
	fn()
	fmt.Println("external")
	_ = int(1)
}
`,
		"core/core_test.go": `package core
import "testing"
func TestInternal(t *testing.T) { Target() }
`,
		"core/external_test.go": `package core_test
import (
	"testing"
	"example.test/project/core"
)
func TestExternal(t *testing.T) { core.Target() }
`,
		"client/client.go": `package client
import "example.test/project/core"
func Call() { core.Target(); core.Generic("x") }
`,
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func findFunction(t *testing.T, r *report, label string) *function {
	t.Helper()
	var found *function
	for _, f := range r.functions {
		if f.label == label {
			if found != nil {
				t.Fatalf("duplicate function %s", label)
			}
			found = f
		}
	}
	if found == nil {
		t.Fatalf("function not found: %s", label)
	}
	return found
}

func TestAnalyzeScopesAndCalls(t *testing.T) {
	dir := fixture(t)
	for _, tc := range []struct {
		scope           string
		target, generic int
	}{
		{"selected", 4, 1},
		{"project", 5, 2},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			r, err := analyze(dir, []string{"example.test/project/core"}, tc.scope, false)
			if err != nil {
				t.Fatal(err)
			}
			for label, count := range map[string]int{
				"example.test/project/core.Target":    tc.target,
				"example.test/project/core.Generic":   tc.generic,
				"example.test/project/core.(A).Do":    1,
				"example.test/project/core.(B).Do":    1,
				"example.test/project/core.Recurse":   1,
				"example.test/project/core.initValue": 1,
			} {
				if got := findFunction(t, r, label).count; got != count {
					t.Errorf("%s count = %d, want %d", label, got, count)
				}
			}
			run := findFunction(t, r, "example.test/project/core.Run")
			target := findFunction(t, r, "example.test/project/core.Target")
			if got := r.edges[edge{run, target}]; got != 2 {
				t.Errorf("Run -> Target = %d, want 2", got)
			}
			rec := findFunction(t, r, "example.test/project/core.Recurse")
			if got := r.edges[edge{rec, rec}]; got != 1 {
				t.Errorf("recursive edge = %d, want 1", got)
			}
			init := findFunction(t, r, "example.test/project/core.<package-init>")
			if got := r.edges[edge{init, findFunction(t, r, "example.test/project/core.initValue")}]; got != 1 {
				t.Errorf("initializer edge = %d, want 1", got)
			}
			var literal *function
			for _, f := range r.functions {
				if strings.HasPrefix(f.label, "example.test/project/core.<func@") {
					literal = f
				}
			}
			if literal == nil || literal.count != 1 || r.edges[edge{literal, target}] != 1 {
				t.Errorf("immediately invoked literal is not attributed correctly: %+v", literal)
			}
			if len(r.unresolved) != 4 || r.externalCalls != 1 {
				t.Errorf("unresolved = %v, external = %d; want 4, 1", r.unresolved, r.externalCalls)
			}
		})
	}
}

func TestAnalyzeTestFilesAndFilters(t *testing.T) {
	dir := fixture(t)
	without, err := analyze(dir, nil, "selected", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := findFunction(t, without, "example.test/project/core.Target").count; got != 5 {
		t.Errorf("without tests Target = %d, want 5", got)
	}
	with, err := analyze(dir, nil, "selected", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := findFunction(t, with, "example.test/project/core.Target").count; got != 7 {
		t.Errorf("with tests Target = %d, want 7", got)
	}
	findFunction(t, with, "example.test/project/core.TestInternal")
	findFunction(t, with, "example.test/project/core_test.TestExternal")
	if _, err := analyze(dir, []string{"missing"}, "selected", false); err == nil {
		t.Error("unmatched filter should fail")
	}
	for _, tc := range []struct {
		path, name, filter string
		want               bool
	}{
		{"example.test/project/core", "core", "core", true},
		{"example.test/project/core/sub", "sub", "example.test/project/core/...", true},
		{"example.test/project/corex", "corex", "example.test/project/core/...", false},
	} {
		if got := matchesPackage(tc.path, tc.name, []string{tc.filter}); got != tc.want {
			t.Errorf("matchesPackage(%q, %q, %q) = %t", tc.path, tc.name, tc.filter, got)
		}
	}
}
