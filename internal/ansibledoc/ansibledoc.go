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

// Implements the drill-down view's "Docs" tab (design-docs/Ideas.md's
// "ansible-doc -s" entry, tui.go): shows a task's own module documentation
// by shelling out to the real `ansible-doc` binary, the same way
// resolved.go shells out to a real `ansible-playbook` for the "Resolved"
// tab - reusing ansible's own knowledge of what modules/collections are
// installed rather than trying to bundle or re-derive it.

package ansibledoc

import (
	"bytes"
	"errors"
	"regexp"
	"strings"

	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// ansiCSI matches an ANSI CSI escape sequence (ESC "[" ... final byte) -
// ansible-doc unconditionally writes a handful of these (confirmed live:
// just SGR bold/underline/reset - "\x1b[1m"/"\x1b[4m"/"\x1b[0m" - around
// its own headers) regardless of whether stdout is a real terminal, so
// they show up in FetchAnsibleDoc's captured output too. tview has no
// ANSI support of its own (tview.TranslateANSI exists, but turning its
// output into real style tags and then still safely escaping every other
// literal "[" a module's own EXAMPLES/docs text might contain - a real
// risk, per this file's own tview.Escape() discipline - isn't worth the
// complexity here); stripping them and showing plain text is simpler and
// still correct.
var ansiCSI = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

// stripANSI removes every ANSI CSI escape sequence from s (see ansiCSI) -
// pulled out of FetchAnsibleDoc as its own function so this pure text
// transform can be unit tested against fixture text directly, without
// needing the real ansible-doc binary on PATH just to exercise it.
func stripANSI(s string) string {
	return ansiCSI.ReplaceAllString(s, "")
}

// FetchRender is FetchAnsibleDoc's result in the shape the Docs tab takes: the
// text, or the error; the zero value (no tab) for an empty action. Every Docs
// tab fetches through it.
func FetchRender(action string) uikit.ResolvedRender {
	if action == "" {
		return uikit.ResolvedRender{}
	}
	text, err := FetchAnsibleDoc(action)
	if err != nil {
		return uikit.ResolvedRender{Err: err.Error()}
	}
	return uikit.ResolvedRender{Text: text}
}

// FetchAnsibleDoc runs `ansible-doc <action>` and returns its stdout, ANSI
// codes stripped (see stripANSI). The plain long-form output is used
// deliberately, not -s's compact playbook-syntax form - live use showed
// it read better for this tab (design-docs/Ideas.md). action is exactly
// whatever the task's own "action" result field reported (see tui.go's
// TaskAction) - ansible-doc resolves both a bare module name ("copy") and
// its FQCN ("ansible.builtin.copy") on its own, so no normalization is
// needed here. A nonzero exit (module not found, ansible-doc missing from
// PATH, etc.) is reported as an error built from stderr - real
// information the Docs tab shows rather than hides (see tui.go's
// DocsTabHidden).
func FetchAnsibleDoc(action string) (string, error) {
	cmd, err := runner.NewToolCommand("ansible-doc", []string{action}, runner.ToolOptions{NoHosts: true})
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = execerr.Fallback("ansible-doc", err)
		}
		return "", errors.New(msg)
	}
	return stripANSI(string(out)), nil
}
