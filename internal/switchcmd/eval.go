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

package switchcmd

import "strings"

// EvalCommand is the word that is no verb: ":eval <expression>" evaluates a Jinja
// expression (design-docs/Eval.md).
const EvalCommand = "eval"

// EvalExpr reports whether line (what follows the ":") is an :eval command, and
// its expression.
func EvalExpr(line string) (expr string, ok bool) {
	line = strings.TrimSpace(line)
	if line == EvalCommand {
		return "", true
	}
	if rest, found := strings.CutPrefix(line, EvalCommand); found && (rest[0] == ' ' || rest[0] == '\t') {
		return strings.TrimSpace(rest), true
	}
	return "", false
}

// WithEval adds "eval" to the verbs a drop-down offers for typed (the start of
// the first word): on an empty line and when it begins with it; not once it is
// typed in full.
func WithEval(items []string, typed string) []string {
	typed = strings.TrimLeft(typed, " \t")
	if typed != EvalCommand && strings.HasPrefix(EvalCommand, typed) {
		return append(items, EvalCommand)
	}
	return items
}

// SplitEvalHost splits a leading "@host " off an :eval expression: the host to
// evaluate for, when it is not the one the screen would pick.
func SplitEvalHost(expr string) (host, rest string) {
	expr = strings.TrimSpace(expr)
	if !strings.HasPrefix(expr, "@") {
		return "", expr
	}
	name, rest, _ := strings.Cut(expr[1:], " ")
	return name, strings.TrimSpace(rest)
}
