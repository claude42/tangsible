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

// Package jinjaeval is what ":eval" needs (design-docs/Eval.md): ansible
// evaluates a Jinja expression in the context of a host and the answer is read
// back. Pure helpers (the template for an expression, the one-line error, the
// text of a value) and the "fresh play" route, a stub playbook that loads the
// host's variables the way a run does. The route that starts from a captured
// snapshot is the live session's, which owns the snapshot.
package jinjaeval

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/uikit"
)

// Placeholder is what a vaulted value is shown as.
const Placeholder = "<vaulted>"

// Template is the template a stub renders for expr: its value as JSON, so a
// dict stays a dict and a number a number. The parentheses keep a filter in
// expr from binding to only its last term ("1 + 1 | to_json" is 1 + (1|to_json)).
// A {{ }} typed around the expression out of habit is dropped.
func Template(expr string) (string, error) {
	expr, err := Clean(expr)
	if err != nil {
		return "", err
	}
	return "{{ (" + expr + ") | to_json }}", nil
}

// Clean checks expr and returns it without the {{ }} around it.
func Clean(expr string) (string, error) {
	expr = strings.TrimSpace(expr)
	if inner, ok := strings.CutPrefix(expr, "{{"); ok {
		if inner, ok = strings.CutSuffix(strings.TrimSpace(inner), "}}"); ok {
			expr = strings.TrimSpace(inner)
		}
	}
	switch {
	case expr == "":
		return "", errors.New("usage: eval <expression>")
	case strings.ContainsAny(expr, "\r\n"):
		return "", errors.New("an expression is one line")
	case strings.Contains(expr, "}}") || strings.Contains(expr, "{%"):
		return "", errors.New("only an expression, no {{ }} or {% %}")
	}
	return expr, nil
}

// CleanError is the one line of ansible's message that says what is wrong:
// without the "Task failed: " in front, and without the origin and source
// excerpt of the stub playbook that follow it.
func CleanError(msg string) string {
	msg = strings.TrimSpace(msg)
	if i := strings.Index(msg, "\n\n"); i >= 0 {
		msg = msg[:i]
	}
	if i := strings.Index(msg, "\nOrigin:"); i >= 0 {
		msg = msg[:i]
	}
	msg = strings.TrimPrefix(msg, "Task failed: ")
	msg = strings.Join(strings.Fields(msg), " ")
	// debug wraps the template's own message in two sentences about its arguments.
	msg = wrapperPrefix.ReplaceAllString(msg, "")
	if msg == "" {
		return "ansible reported an error"
	}
	return msg
}

var wrapperPrefix = regexp.MustCompile(`^(Finalization of task args for '[^']*' failed: )?(Error while resolving value for '[^']*': )?`)

// Text is the value as text: a string as it is, anything else as YAML.
func Text(raw json.RawMessage) (string, error) {
	n, err := parseValue(raw)
	if err != nil {
		return "", err
	}
	return nodeText(n)
}

func parseValue(raw json.RawMessage) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 {
		return nil, errors.New("the value could not be read")
	}
	return doc.Content[0], nil
}

func nodeText(n *yaml.Node) (string, error) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" {
		return n.Value, nil
	}
	uikit.ClearYAMLStyle(n)
	quoteYAML11Words(n)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return "", err
	}
	enc.Close()
	return strings.TrimRight(buf.String(), "\n"), nil
}

// yaml11Word matches the words YAML 1.1 reads as booleans: yaml.v3 (1.2) leaves
// them unquoted, ansible's parser would not read them as strings.
var yaml11Word = regexp.MustCompile(`^(?i:y|n|yes|no|on|off|true|false)$`)

func quoteYAML11Words(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" && yaml11Word.MatchString(n.Value) {
		n.Style = yaml.DoubleQuotedStyle
	}
	for _, c := range n.Content {
		quoteYAML11Words(c)
	}
}

// redacted is what ansible's debug shows in place of a vaulted value.
const redacted = "$REDACTED$"

// MaskedText is plain (a value, vaulted parts in clear) as text with every
// string that ansible's own redaction (red, the same expression through
// debug) touched replaced by Placeholder. A string only partly redacted
// ("pw=$REDACTED$") is replaced as a whole, and so is a whole list or dict
// whose shape differs from its redacted twin (a key that was itself redacted):
// when in doubt, hide. red empty leaves plain as it is.
func MaskedText(plain, red json.RawMessage) (string, error) {
	p, err := parseValue(plain)
	if err != nil {
		return "", err
	}
	if len(red) > 0 {
		if r, err := parseValue(red); err == nil {
			p = overlay(p, r)
		}
	}
	return nodeText(p)
}

func placeholderNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: Placeholder}
}

// hasRedaction reports whether n holds a redacted string anywhere.
func hasRedaction(n *yaml.Node) bool {
	if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, redacted) {
		return true
	}
	for _, c := range n.Content {
		if hasRedaction(c) {
			return true
		}
	}
	return false
}

func overlay(p, r *yaml.Node) *yaml.Node {
	if r.Kind == yaml.ScalarNode && strings.Contains(r.Value, redacted) {
		return placeholderNode()
	}
	if p.Kind != r.Kind {
		if hasRedaction(r) {
			return placeholderNode()
		}
		return p
	}
	switch p.Kind {
	case yaml.MappingNode:
		red := map[string]*yaml.Node{}
		for i := 0; i+1 < len(r.Content); i += 2 {
			red[r.Content[i].Value] = r.Content[i+1]
		}
		for i := 0; i+1 < len(p.Content); i += 2 {
			rv, ok := red[p.Content[i].Value]
			if !ok {
				if hasRedaction(r) {
					return placeholderNode() // a key was redacted: the shapes no longer match
				}
				continue
			}
			p.Content[i+1] = overlay(p.Content[i+1], rv)
		}
	case yaml.SequenceNode:
		if len(p.Content) != len(r.Content) {
			if hasRedaction(r) {
				return placeholderNode()
			}
			return p
		}
		for i := range p.Content {
			p.Content[i] = overlay(p.Content[i], r.Content[i])
		}
	}
	return p
}

// MentionsFacts says whether expr may need gathered facts.
func MentionsFacts(expr string) bool {
	return strings.Contains(expr, "ansible_") || strings.Contains(expr, "facts")
}
