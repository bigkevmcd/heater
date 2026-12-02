package main

import (
	"bytes"
	"fmt"
	"html"
	"sort"
	"strings"
)

func markdownCode(s string, table bool) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if table {
		s = strings.ReplaceAll(s, "|", `\|`)
	}
	delimiter := "`"
	for strings.Contains(s, delimiter) {
		delimiter += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") || (strings.HasPrefix(s, " ") && strings.HasSuffix(s, " ")) {
		s = " " + s + " "
	}
	return delimiter + s + delimiter
}

func colour(count int) string {
	switch {
	case count >= 3:
		return "red"
	case count == 2:
		return "amber"
	case count == 1:
		return "green"
	default:
		return "grey"
	}
}

func renderReport(r *report) []byte {
	var out bytes.Buffer
	fmt.Fprintln(&out, "# Go static call report")
	fmt.Fprintf(&out, "\nProject: %s  \n", markdownCode(r.dir, false))
	if len(r.filters) == 0 {
		fmt.Fprintln(&out, "Packages: all  ")
	} else {
		fmt.Fprintf(&out, "Package filters: %s  \n", markdownCode(strings.Join(r.filters, ", "), false))
	}
	fmt.Fprintf(&out, "Caller scope: %s  \n", r.scope)
	fmt.Fprintf(&out, "Test files included: %t\n", r.tests)
	if r.exportedOnly {
		fmt.Fprintln(&out, "Functions shown: exported only")
	}
	fmt.Fprintln(&out, "\nCounts are static call sites, not runtime calls. Each call expression counts once, including calls inside loops.")
	fmt.Fprintln(&out, "Only project functions are counted; built-ins, type conversions and external calls are excluded.")
	fmt.Fprintln(&out, "Interface dispatch and function-value calls are unresolved rather than attributed to a guessed target.")
	fmt.Fprintln(&out, "Edges show calls between selected functions; recursive calls may make this a graph rather than a tree.")
	if r.exportedOnly {
		fmt.Fprintln(&out, "Counts include calls from non-exported functions within the caller scope, even though those functions are hidden from the graph and table.")
	}
	fmt.Fprintf(&out, "External call sites excluded from the caller scope: %d. Unresolved dynamic call sites: %d.\n", r.externalCalls, len(r.unresolved))
	fmt.Fprintln(&out, "\nColour key: grey = 0, green = 1, amber = 2, red = 3 or more call sites.")

	var selected []*function
	for _, f := range r.functions {
		if f.selected && (!r.exportedOnly || f.exported) {
			selected = append(selected, f)
		}
	}
	ids := make(map[*function]string, len(selected))
	fmt.Fprintln(&out, "\n## Call graph\n\n```mermaid\nflowchart TD")
	if len(selected) == 0 {
		if r.exportedOnly {
			fmt.Fprintln(&out, `    empty["No exported functions in selected packages"]`)
		} else {
			fmt.Fprintln(&out, `    empty["No functions in selected packages"]`)
		}
	}
	for i, f := range selected {
		id := fmt.Sprintf("n%d", i)
		ids[f] = id
		fmt.Fprintf(&out, "    %s[\"%s<br/>%d call sites\"]:::%s\n", id, html.EscapeString(f.label), f.count, colour(f.count))
	}
	type graphEdge struct {
		from, to string
		count    int
	}
	var edges []graphEdge
	for e, count := range r.edges {
		from, fromVisible := ids[e.from]
		to, toVisible := ids[e.to]
		if fromVisible && toVisible {
			edges = append(edges, graphEdge{from, to, count})
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].from != edges[j].from {
			return edges[i].from < edges[j].from
		}
		return edges[i].to < edges[j].to
	})
	for _, e := range edges {
		fmt.Fprintf(&out, "    %s -->|\"%d\"| %s\n", e.from, e.count, e.to)
	}
	fmt.Fprintln(&out, "    classDef grey fill:#f3f4f6,stroke:#6b7280,color:#000")
	fmt.Fprintln(&out, "    classDef green fill:#dcfce7,stroke:#15803d,color:#000")
	fmt.Fprintln(&out, "    classDef amber fill:#fef3c7,stroke:#b45309,color:#000")
	fmt.Fprintln(&out, "    classDef red fill:#fee2e2,stroke:#b91c1c,color:#000")
	fmt.Fprintln(&out, "```")

	sort.Slice(selected, func(i, j int) bool {
		if selected[i].count != selected[j].count {
			return selected[i].count > selected[j].count
		}
		if selected[i].label != selected[j].label {
			return selected[i].label < selected[j].label
		}
		return selected[i].location < selected[j].location
	})
	fmt.Fprintln(&out, "\n## Functions by call-site count\n\n| Colour | Function | Call sites | Definition |\n|---|---|---:|---|")
	for _, f := range selected {
		fmt.Fprintf(&out, "| %s | %s | %d | %s |\n", colour(f.count), markdownCode(f.label, true), f.count, markdownCode(f.location, true))
	}
	if len(r.unresolved) > 0 {
		fmt.Fprintln(&out, "\n## Unresolved dynamic calls\n\nThese sites have no statically determined concrete target and are not included in function counts.")
		fmt.Fprintln(&out, "\n| Caller | Location | Expression |\n|---|---|---|")
		for _, call := range r.unresolved {
			fmt.Fprintf(&out, "| %s | %s | %s |\n", markdownCode(call.caller, true), markdownCode(call.location, true), markdownCode(call.expression, true))
		}
	}
	return out.Bytes()
}
