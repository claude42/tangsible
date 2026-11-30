package eeinit

import (
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Filters are looked for by the names of the filter rules only (Rules, Kind
// "filter"): there is no host lookup for them, and a filter is a Jinja call
// a regular expression can find without a parser. A hit in a string that
// is not a Jinja expression (a shell command with a "| json_query") is
// possible and shown with its location, like any other evidence.

// filterPattern matches "| name" for the rule filters, the name optionally
// fully qualified.
func filterPattern() *regexp.Regexp {
	var names []string
	for _, r := range Rules {
		if r.Kind == "filter" {
			names = append(names, regexp.QuoteMeta(r.Plugin))
			if i := strings.LastIndex(r.Plugin, "."); i >= 0 {
				names = append(names, regexp.QuoteMeta(r.Plugin[i+1:]))
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	// Longest first, so a qualified name wins over its short tail.
	return regexp.MustCompile(`\|\s*(` + strings.Join(names, "|") + `)\b`)
}

// filterRule is the rule (and so the fully qualified name) a written filter
// name belongs to.
func filterRule(written string) (string, bool) {
	for _, r := range Rules {
		if r.Kind == "filter" && (r.Plugin == written || strings.HasSuffix(r.Plugin, "."+written)) {
			return r.Plugin, true
		}
	}
	return "", false
}

// ScanFilters finds the rule filters a YAML file uses, in every string
// scalar (like ScanLookups).
func ScanFilters(path string, data []byte) []Plugin {
	re := filterPattern()
	var doc yaml.Node
	if re == nil || yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	var out []Plugin
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.ScalarNode {
			if n.ShortTag() == "!!str" {
				out = append(out, filtersIn(re, n.Value, func(offset int) string { return scalarLoc(path, n, offset) })...)
			}
			return
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc.Content[0])
	return out
}

// ScanTemplateFilters finds the rule filters a Jinja template file uses
// ({# ... #} comments removed, line numbers kept).
func ScanTemplateFilters(path, text string) []Plugin {
	re := filterPattern()
	if re == nil {
		return nil
	}
	text = jinjaComment.ReplaceAllStringFunc(text, func(c string) string {
		return strings.Repeat("\n", strings.Count(c, "\n"))
	})
	return filtersIn(re, text, func(offset int) string {
		return path + ":" + strconv.Itoa(1+strings.Count(text[:offset], "\n"))
	})
}

func filtersIn(re *regexp.Regexp, text string, loc func(int) string) []Plugin {
	if !strings.Contains(text, "|") {
		return nil
	}
	var out []Plugin
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		written := text[m[2]:m[3]]
		if fqcn, ok := filterRule(written); ok {
			out = append(out, Plugin{Kind: "filter", FQCN: fqcn, Label: written, Loc: loc(m[0]), Controller: true})
		}
	}
	return out
}
