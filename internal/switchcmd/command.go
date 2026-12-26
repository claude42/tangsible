// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package switchcmd is the logic behind the command line that switches from
// one verb to another inside a running tangsible (design-docs/SwitchVerb.md):
// reading what was typed, refusing what cannot work, and completing it from the
// command the screen was started with. It is pure apart from the lookups it is
// given; the screen is uikit.CommandLine and the exec is in package session.
package switchcmd

import (
	"fmt"
	"strings"
	"unicode"

	"code.aw.net/claude/tangsible/internal/config"
)

// Command is a verb with its arguments: what a screen was started with, or
// what the user asked to switch to. Args never hold --here (Here does).
type Command struct {
	Verb config.Verb
	Args []string
	Here bool
	// Quit asks to leave tangsible instead (":q", ":q!"); nothing else is set.
	Quit bool
	// Scenario is the Molecule scenario the screen last worked on (the role
	// view's step dialog): not an argument, only what "test" is suggested with.
	Scenario string
	// TestRoot is the root of the collection whose scenarios are this screen's
	// tests (the role view of a role with no molecule/ of its own): "test" is
	// then suggested without the role, and starts in that directory.
	TestRoot string
	// Dir is the directory the new process starts in; "" is the current one.
	Dir string
}

// Line is the command as the user would type it after "tangsible ".
func (c Command) Line() string { return Join(append([]string{string(c.Verb)}, c.Args...)) }

// Argv is the argument vector of the process to start: the verb, --here if
// it applies, then the arguments.
func (c Command) Argv() []string {
	out := []string{string(c.Verb)}
	if c.Here {
		out = append(out, config.HereFlag)
	}
	return append(out, c.Args...)
}

// Split reads line as a shell would: words separated by blanks, single and
// double quotes and backslashes to keep blanks inside a word.
func Split(line string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inWord := false
	var quote rune
	escaped := false
	for _, r := range line {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				escaped = true
			default:
				cur.WriteRune(r)
			}
		case r == '\\':
			escaped, inWord = true, true
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case unicode.IsSpace(r):
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unbalanced quote")
	}
	if escaped {
		cur.WriteRune('\\')
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out, nil
}

// Join is Split's inverse: words with a blank or a quote in them are quoted.
func Join(words []string) string {
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = quote(w)
	}
	return strings.Join(parts, " ")
}

func quote(w string) string {
	if w == "" {
		return "''"
	}
	if !strings.ContainsFunc(w, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(`'"\`, r)
	}) {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}

// Started is the command this process was started with (after the project
// root was found and --here taken out), set by session.Main.
var Started Command
