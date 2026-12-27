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

package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/uikit"
)

// The pure half of ":eval" (design-docs/Eval.md): ansible evaluates the
// expression, this reads and renders its answer.

// evalLine reports whether line (what follows the ":") is an :eval command, and
// its expression.
func evalLine(line string) (expr string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "eval" {
		return "", true
	}
	if rest, found := strings.CutPrefix(line, "eval"); found && (rest[0] == ' ' || rest[0] == '\t') {
		return strings.TrimSpace(rest), true
	}
	return "", false
}

// evalTemplate is the template the stub renders for expr: its value as JSON, so
// a dict stays a dict and a number a number. The parentheses keep a filter in
// expr from binding to only its last term ("1 + 1 | to_json" is 1 + (1|to_json)).
// A {{ }} typed around the expression out of habit is dropped.
func evalTemplate(expr string) (string, error) {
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
	return "{{ (" + expr + ") | to_json }}", nil
}

// evalExpression has ansible evaluate expr for host, with the variables of
// snapshot (a task's captured task_vars), and returns the value as JSON. The
// stub is the Resolved tab's (renderTaskValues).
func evalExpression(expr, taskPath, host string, rest []string, snapshot json.RawMessage, playbookDir string) (json.RawMessage, error) {
	tpl, err := evalTemplate(expr)
	if err != nil {
		return nil, err
	}
	snapFile, err := os.CreateTemp("", "tangsible-eval-snapshot-*.json")
	if err != nil {
		return nil, err
	}
	snapPath := snapFile.Name()
	defer os.Remove(snapPath)
	_, werr := snapFile.Write(withoutBecome(snapshot))
	snapFile.Close()
	if werr != nil {
		return nil, werr
	}
	text, err := renderTaskValues(taskPath, tpl, host, rest, snapPath, playbookDir)
	if err != nil {
		return nil, errors.New(cleanEvalError(err.Error()))
	}
	out := strings.TrimSpace(text)
	if !json.Valid([]byte(out)) {
		return nil, fmt.Errorf("ansible's answer could not be read: %s", uikit.TruncateRunes(out, 200))
	}
	return json.RawMessage(out), nil
}

// cleanEvalError is the one line of ansible's message that says what is wrong:
// without the "Task failed: " in front, and without the origin and source
// excerpt of the stub playbook that follow it.
func cleanEvalError(msg string) string {
	msg = strings.TrimSpace(msg)
	if i := strings.Index(msg, "\n\n"); i >= 0 {
		msg = msg[:i]
	}
	if i := strings.Index(msg, "\nOrigin:"); i >= 0 {
		msg = msg[:i]
	}
	msg = strings.TrimPrefix(msg, "Task failed: ")
	msg = strings.Join(strings.Fields(msg), " ")
	if msg == "" {
		return "ansible reported an error"
	}
	return msg
}

// evalText is the value as text: a string as it is, anything else as YAML.
func evalText(raw json.RawMessage) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 {
		return "", errors.New("the value could not be read")
	}
	n := doc.Content[0]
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

// evalShown is text as the screen shows it: what the mask knows to be secret
// replaced by the placeholder.
func evalShown(text string, mask vaultMask) string {
	if m := newSecretMasker(mask.Secrets); m != nil {
		return m.mask(text)
	}
	return text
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
