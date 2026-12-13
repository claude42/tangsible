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

// Package jinjawrap rewrites a Jinja template so that rendering it does not
// fail on an undefined variable: every {{ expr }} becomes
// {{ (expr) | default("<marked {{ expr }}>") }}, so an expression that
// cannot be resolved renders as its own text, wrapped in marker characters
// the caller can find again (and show differently) in the output.
// design-docs/Tangsible template.md, "Undefined variables".
//
// Pure: no ansible, no files. It scans the template with just enough of
// Jinja's lexer to find the expression tags - comments, {% raw %} blocks,
// statement tags and string literals are skipped correctly - and gives up
// (ok=false) on anything it cannot be sure about, so a caller falls back to
// the plain render and its real error.
package jinjawrap

import (
	"regexp"
	"strings"
)

// MarkStart and MarkEnd (private-use code points) surround the text of an
// expression that could not be resolved, in the rendered output.
const (
	MarkStart = ""
	MarkEnd   = ""
)

// delimiterOverride matches the "#jinja2: ..." header line that can change
// the tag delimiters (variable_start_string and friends).
var delimiterOverride = regexp.MustCompile(`^#jinja2:[^\n]*_string\s*:`)

// endRaw finds the end of a {% raw %} block.
var endRaw = regexp.MustCompile(`\{%[-+]?\s*endraw\s*[-+]?%\}`)

// WrapUndefined returns source with every {{ expr }} wrapped as described
// in the package comment. An expression for which keep returns true is not
// evaluated at all: it is replaced by its own marked text. That is for an
// expression that raises on an undefined name inside itself (a ~ b,
// hostvars[x].y), which default() on the result never gets to see; a nil
// keep keeps nothing. ok is false when source cannot be rewritten safely
// (a delimiter override, an unterminated tag).
func WrapUndefined(source string, keep func(expr string) bool) (wrapped string, ok bool) {
	if delimiterOverride.MatchString(source) {
		return "", false
	}
	var out strings.Builder
	out.Grow(len(source) + len(source)/2)

	i := 0
	for i < len(source) {
		open := strings.IndexByte(source[i:], '{')
		if open < 0 {
			out.WriteString(source[i:])
			break
		}
		open += i
		out.WriteString(source[i:open])
		if open+1 >= len(source) {
			out.WriteString(source[open:])
			break
		}

		switch source[open+1] {
		case '#':
			end := strings.Index(source[open+2:], "#}")
			if end < 0 {
				return "", false
			}
			end += open + 2 + 2
			out.WriteString(source[open:end])
			i = end

		case '%':
			end := statementEnd(source, open+2)
			if end < 0 {
				return "", false
			}
			end += 2
			out.WriteString(source[open:end])
			i = end
			if isRawStart(source[open:end]) {
				loc := endRaw.FindStringIndex(source[i:])
				if loc == nil {
					return "", false
				}
				out.WriteString(source[i : i+loc[1]])
				i += loc[1]
			}

		case '{':
			end := expressionEnd(source, open+2)
			if end < 0 {
				return "", false
			}
			out.WriteString(wrapExpression(source[open+2:end], keep))
			i = end + 2

		default:
			out.WriteByte('{')
			i = open + 1
		}
	}
	return out.String(), true
}

// wrapExpression rewrites one tag's inner text (between "{{" and "}}",
// whitespace-control dashes included) and returns the whole new tag.
func wrapExpression(inner string, keep func(string) bool) string {
	core := inner
	left, right := "", ""
	if strings.HasPrefix(core, "-") {
		left, core = "-", core[1:]
	}
	if strings.HasSuffix(core, "-") {
		right, core = "-", core[:len(core)-1]
	}
	expr := strings.TrimSpace(core)
	if expr == "" {
		return "{{" + inner + "}}"
	}
	literal := StringLiteral(MarkStart + "{{ " + strings.Join(strings.Fields(expr), " ") + " }}" + MarkEnd)
	if keep != nil && keep(expr) {
		return "{{" + left + " " + literal + " " + right + "}}"
	}
	// Parentheses: a filter binds tighter than ~, + or an inline if, so
	// without them default() would apply to the last operand only.
	return "{{" + left + " (" + core + ") | default(" + literal + ") " + right + "}}"
}

// statementEnd is the index of the "%}" closing a statement tag whose body
// starts at from, skipping string literals; -1 if there is none.
func statementEnd(s string, from int) int {
	var quote byte
	for k := from; k < len(s); k++ {
		c := s[k]
		switch {
		case quote != 0:
			if c == '\\' {
				k++
			} else if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '%' && k+1 < len(s) && s[k+1] == '}':
			return k
		}
	}
	return -1
}

// expressionEnd is the index of the "}}" closing an expression tag whose
// body starts at from; -1 if there is none. Like Jinja's lexer it ignores a
// "}}" inside a string literal or inside brackets, so {{ {'a': {'b': 1}} }}
// ends at the last pair.
func expressionEnd(s string, from int) int {
	var quote byte
	depth := 0
	for k := from; k < len(s); k++ {
		c := s[k]
		switch {
		case quote != 0:
			if c == '\\' {
				k++
			} else if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']':
			if depth > 0 {
				depth--
			}
		case c == '}':
			if depth > 0 {
				depth--
			} else if k+1 < len(s) && s[k+1] == '}' {
				return k
			}
		}
	}
	return -1
}

// isRawStart reports whether tag (a whole {% ... %} statement) opens a raw
// block.
func isRawStart(tag string) bool {
	return strings.Trim(tag[2:len(tag)-2], "-+ \t\r\n") == "raw"
}

// StringLiteral quotes s as a Jinja double-quoted string literal, backslash-
// escaping any backslash or double quote in it.
func StringLiteral(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '"' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// Segment is a run of rendered text: Marked ones are an expression that
// could not be resolved, shown as its own {{ ... }} text, without the
// marker characters.
type Segment struct {
	Text   string
	Marked bool
}

// Split cuts rendered text into plain and marked segments, in order.
// Markers that don't pair up are dropped.
func Split(rendered string) []Segment {
	var segs []Segment
	for rendered != "" {
		start := strings.Index(rendered, MarkStart)
		if start < 0 {
			break
		}
		end := strings.Index(rendered[start+len(MarkStart):], MarkEnd)
		if end < 0 {
			break
		}
		end += start + len(MarkStart)
		if start > 0 {
			segs = append(segs, Segment{Text: rendered[:start]})
		}
		segs = append(segs, Segment{Text: rendered[start+len(MarkStart) : end], Marked: true})
		rendered = rendered[end+len(MarkEnd):]
	}
	if rest := strings.NewReplacer(MarkStart, "", MarkEnd, "").Replace(rendered); rest != "" {
		segs = append(segs, Segment{Text: rest})
	}
	return segs
}

// Count is the number of marked segments in rendered.
func Count(rendered string) int {
	n := 0
	for _, s := range Split(rendered) {
		if s.Marked {
			n++
		}
	}
	return n
}
