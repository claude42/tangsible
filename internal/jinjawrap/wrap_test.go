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

package jinjawrap

import (
	"reflect"
	"strings"
	"testing"
)

// lit is the marked fallback literal WrapUndefined builds for expr.
func lit(expr string) string {
	return `"` + MarkStart + "{{ " + expr + " }}" + MarkEnd + `"`
}

func TestWrapUndefined(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain text", "no tags here\n", "no tags here\n"},
		{"a lone brace", "a { b } c {", "a { b } c {"},
		{"simple", "x={{ a }}", "x={{ (" + " a " + ") | default(" + lit("a") + ") }}"},
		{"no spaces", "{{a}}", "{{ (a) | default(" + lit("a") + ") }}"},
		{"filter chain", "{{ a | upper }}", "{{ ( a | upper ) | default(" + lit("a | upper") + ") }}"},
		{"inline if keeps its meaning", "{{ a if b else c }}", "{{ ( a if b else c ) | default(" + lit("a if b else c") + ") }}"},
		{"whitespace control is kept", "x {{- a -}} y", "x {{- ( a ) | default(" + lit("a") + ") -}} y"},
		{"left dash only", "{{- a }}", "{{- ( a ) | default(" + lit("a") + ") }}"},
		{"multi-line expression", "{{ a\n  | upper }}", "{{ ( a\n  | upper ) | default(" + lit("a | upper") + ") }}"},
		{"empty tag is left alone", "{{ }}", "{{ }}"},
		{"two on a line", "{{ a }}{{ b }}", "{{ ( a ) | default(" + lit("a") + ") }}{{ ( b ) | default(" + lit("b") + ") }}"},
		{"comment is skipped", "{# {{ a }} #}{{ b }}", "{# {{ a }} #}{{ ( b ) | default(" + lit("b") + ") }}"},
		{"statement is skipped", "{% if a %}{{ b }}{% endif %}", "{% if a %}{{ ( b ) | default(" + lit("b") + ") }}{% endif %}"},
		{"statement with a string holding the closer", `{% set s = "%}" %}{{ s }}`, `{% set s = "%}" %}{{ ( s ) | default(` + lit("s") + `) }}`},
		{"raw block is skipped", "{% raw %}{{ a }}{% endraw %}{{ b }}", "{% raw %}{{ a }}{% endraw %}{{ ( b ) | default(" + lit("b") + ") }}"},
		{"raw with whitespace control", "{%- raw -%}{{ a }}{%- endraw -%}", "{%- raw -%}{{ a }}{%- endraw -%}"},
		{"closer inside a string literal", `{{ "}}" }}`, `{{ ( "}}" ) | default("` + MarkStart + `{{ \"}}\" }}` + MarkEnd + `") }}`},
		{"nested braces", "{{ {'a': {'b': 1}} }}", "{{ ( {'a': {'b': 1}} ) | default(" + lit("{'a': {'b': 1}}") + ") }}"},
		{"index with a quote", `{{ d['k"x'] }}`, `{{ ( d['k"x'] ) | default("` + MarkStart + `{{ d['k\"x'] }}` + MarkEnd + `") }}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := WrapUndefined(c.in, nil)
			if !ok {
				t.Fatalf("not ok for %q", c.in)
			}
			if got != c.want {
				t.Errorf("WrapUndefined(%q)\n got  %q\n want %q", c.in, got, c.want)
			}
		})
	}
}

func TestWrapUndefinedKeep(t *testing.T) {
	keep := func(expr string) bool { return strings.Contains(expr, "bad") }
	got, ok := WrapUndefined("{{ good }} {{- a ~ bad -}} {{ x }}", keep)
	if !ok {
		t.Fatal("not ok")
	}
	want := "{{ ( good ) | default(" + lit("good") + ") }} {{- " + lit("a ~ bad") + " -}} {{ ( x ) | default(" + lit("x") + ") }}"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestWrapUndefinedGivesUp(t *testing.T) {
	for name, in := range map[string]string{
		"unterminated expression": "a {{ b",
		"unterminated comment":    "a {# b",
		"unterminated statement":  "a {% if b",
		"unterminated raw":        "{% raw %}{{ a }}",
		"delimiter override":      "#jinja2:variable_start_string:'[%', variable_end_string:'%]'\n[% a %]\n",
	} {
		if got, ok := WrapUndefined(in, nil); ok {
			t.Errorf("%s: expected ok=false, got %q", name, got)
		}
	}
	// A header that is not a delimiter override is fine.
	if _, ok := WrapUndefined("#jinja2: trim_blocks: False\n{{ a }}", nil); !ok {
		t.Error("a #jinja2: header without delimiters must not block the rewrite")
	}
}

func TestSplitAndCount(t *testing.T) {
	in := "port = " + MarkStart + "{{ http_port }}" + MarkEnd + "\nname = x " + MarkStart + "{{ n }}" + MarkEnd
	want := []Segment{
		{Text: "port = "},
		{Text: "{{ http_port }}", Marked: true},
		{Text: "\nname = x "},
		{Text: "{{ n }}", Marked: true},
	}
	if got := Split(in); !reflect.DeepEqual(got, want) {
		t.Errorf("Split = %#v, want %#v", got, want)
	}
	if got := Count(in); got != 2 {
		t.Errorf("Count = %d, want 2", got)
	}
	if got := Split("plain"); !reflect.DeepEqual(got, []Segment{{Text: "plain"}}) {
		t.Errorf("Split(plain) = %#v", got)
	}
	if got := Split(""); len(got) != 0 {
		t.Errorf("Split(empty) = %#v", got)
	}
	// A stray marker doesn't swallow text.
	if got := Split("a" + MarkStart + "b"); !reflect.DeepEqual(got, []Segment{{Text: "ab"}}) {
		t.Errorf("Split(stray) = %#v", got)
	}
}
