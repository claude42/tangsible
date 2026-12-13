// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
// Package lint runs ansible-lint over a directory tree and turns its output
// into a file tree with findings (design-docs/Linting.md). Parsing and
// tree building are pure; the screen (screen.go) is a standalone verb's own,
// like internal/host's.
package lint

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Severity is ansible-lint's severity, ordered from least to most severe.
type Severity int

const (
	SevInfo Severity = iota
	SevMinor
	SevMajor
	SevCritical
	SevBlocker
)

// ParseSeverity maps ansible-lint's name to a Severity. An unknown name counts
// as major: a finding is never played down.
func ParseSeverity(s string) Severity {
	switch strings.ToLower(s) {
	case "info":
		return SevInfo
	case "minor":
		return SevMinor
	case "major":
		return SevMajor
	case "critical":
		return SevCritical
	case "blocker":
		return SevBlocker
	}
	return SevMajor
}

// String is ansible-lint's name for the severity.
func (s Severity) String() string {
	switch s {
	case SevInfo:
		return "info"
	case SevMinor:
		return "minor"
	case SevMajor:
		return "major"
	case SevCritical:
		return "critical"
	case SevBlocker:
		return "blocker"
	}
	return "unknown"
}

// Major reports whether the severity is major or above (the failure color).
func (s Severity) Major() bool { return s >= SevMajor }

// Finding is one ansible-lint result.
type Finding struct {
	Rule        string // e.g. "name[casing]"
	Description string
	URL         string
	Categories  []string // e.g. ["idiom", "command-shell"]
	Path        string   // relative to the project directory, slash separated
	Line        int      // 1-based, 0 when ansible-lint gave none
	Column      int      // 1-based, 0 when ansible-lint gave none
	Severity    Severity
	// Fixable: the fix run (RunFix) takes this finding away.
	Fixable bool
}

type rawFinding struct {
	CheckName   string   `json:"check_name"`
	Description string   `json:"description"`
	URL         string   `json:"url"`
	Categories  []string `json:"categories"`
	Severity    string   `json:"severity"`
	Location    struct {
		Path  string `json:"path"`
		Lines struct {
			Begin json.RawMessage `json:"begin"`
		} `json:"lines"`
		Positions struct {
			Begin struct {
				Line   int `json:"line"`
				Column int `json:"column"`
			} `json:"begin"`
		} `json:"positions"`
	} `json:"location"`
}

// ParseFindings reads `ansible-lint -f json` (code-climate) output. Empty
// input is no findings. Findings are sorted by path, line, column and rule.
func ParseFindings(data []byte) ([]Finding, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var raw []rawFinding
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("ansible-lint output is not JSON: %w", err)
	}
	out := make([]Finding, 0, len(raw))
	for _, r := range raw {
		line, col := r.Location.Positions.Begin.Line, r.Location.Positions.Begin.Column
		if line == 0 {
			line = beginLine(r.Location.Lines.Begin)
		}
		out = append(out, Finding{
			Rule:        r.CheckName,
			Description: r.Description,
			URL:         r.URL,
			Categories:  r.Categories,
			Path:        filepath.ToSlash(filepath.Clean(r.Location.Path)),
			Line:        line,
			Column:      col,
			Severity:    ParseSeverity(r.Severity),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		return a.Rule < b.Rule
	})
	return out, nil
}

// beginLine reads lines.begin, which is a number or an object with a line.
func beginLine(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var obj struct {
		Line int `json:"line"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Line
	}
	return 0
}

// Log is what `ansible-lint -vv` says about the files it considered.
type Log struct {
	Examined []string // paths it looked at, clean ones included
	Excluded []string // paths it left out (exclude_paths and its own)
}

var (
	ansiRE     = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	examinedRE = regexp.MustCompile(`^DEBUG\s+Examining (.+) of type \S+$`)
	excludedRE = regexp.MustCompile(`^DEBUG\s+Excluded: (.+)$`)
)

// ParseLog reads the debug lines of ansible-lint's stderr. This is a debug
// log, not an interface: lines it cannot read are ignored (AnsibleInternals.md).
func ParseLog(stderr []byte) Log {
	var l Log
	for _, line := range strings.Split(ansiRE.ReplaceAllString(string(stderr), ""), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if m := examinedRE.FindStringSubmatch(line); m != nil {
			l.Examined = append(l.Examined, filepath.ToSlash(filepath.Clean(m[1])))
		} else if m := excludedRE.FindStringSubmatch(line); m != nil {
			l.Excluded = append(l.Excluded, filepath.ToSlash(filepath.Clean(m[1])))
		}
	}
	return l
}
