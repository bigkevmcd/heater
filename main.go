package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func normalizeLegacyFlags(args []string) []string {
	normalized := append([]string(nil), args...)
	takesValue := map[string]bool{"--package": true, "--count-scope": true, "--output": true}
	for i := 0; i < len(normalized); i++ {
		arg := normalized[i]
		if arg == "--" {
			break
		}
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "-package", "-count-scope", "-output", "-tests", "-exported-only":
			normalized[i] = "-" + arg
			name = "-" + name
		}
		if takesValue[name] && !strings.Contains(arg, "=") && i+1 < len(normalized) {
			i++
		}
	}
	return normalized
}

func run(args []string, stdout, stderr io.Writer) error {
	var filters []string
	var scope, output string
	var tests, exportedOnly bool
	cmd := &cobra.Command{
		Use:           "heater [options] <Go project directory>",
		Short:         "Generate a static Go call graph and call-site counts",
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, args []string) error {
			for _, filter := range filters {
				if strings.TrimSpace(filter) == "" {
					return errors.New("package filter cannot be empty")
				}
			}
			if scope != "selected" && scope != "project" {
				return fmt.Errorf("invalid count scope %q: use selected or project", scope)
			}
			dir, err := filepath.Abs(args[0])
			if err != nil {
				return fmt.Errorf("resolve project directory: %w", err)
			}
			info, err := os.Stat(dir)
			if err != nil {
				return fmt.Errorf("open project directory: %w", err)
			}
			if !info.IsDir() {
				return fmt.Errorf("%s is not a directory", dir)
			}
			report, err := analyze(dir, filters, scope, tests)
			if err != nil {
				return err
			}
			report.exportedOnly = exportedOnly
			data := renderReport(report)
			if output == "-" {
				if _, err := stdout.Write(data); err != nil {
					return fmt.Errorf("write report: %w", err)
				}
				return nil
			}
			if err := os.WriteFile(output, data, 0o666); err != nil {
				return fmt.Errorf("write report %q: %w", output, err)
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&filters, "package", nil, "package name, import path, or import path ending in /... (repeatable)")
	cmd.Flags().StringVar(&scope, "count-scope", "selected", "count calls from selected packages or the whole project: selected or project")
	cmd.Flags().BoolVar(&tests, "tests", false, "include test files")
	cmd.Flags().BoolVar(&exportedOnly, "exported-only", false, "show only exported functions and methods")
	cmd.Flags().StringVar(&output, "output", "-", "Markdown output file; - writes to stdout")
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs(normalizeLegacyFlags(args))
	return cmd.Execute()
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "heater:", err)
		os.Exit(1)
	}
}
