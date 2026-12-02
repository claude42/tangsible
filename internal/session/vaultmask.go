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

// Masks vault-protected values in a captured task_vars snapshot for the
// places that must not show them (the Resolved tab, the watch panel's
// autocomplete) - design-docs/Data Tagging.md. The child-side half is
// callback/tangsible_events.py's tangsible_snapshot.
package session

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"code.aw.net/claude/tangsible/internal/origin"
)

const (
	vaultPlaceholder = "<vaulted>"
	// minMaskedSecretLen: a shorter secret ("1", "yes") would shred every
	// value it happens to occur in, so it is only masked as a whole value.
	// wordOnlyMaxLen: up to this length a secret is masked inside another
	// string only as a whole word (the same thresholds as ansible-core 2.22).
	minMaskedSecretLen = 4
	wordOnlyMaxLen     = 6

	// debugSnapshotExpr asks the debugger REPL for task_vars plus the
	// vault description; the helper lives in the callback plugin.
	debugSnapshotExpr = `__import__('sys').modules['ansible.plugins.callback.tangsible_events'].tangsible_snapshot(task_vars)`
)

// vaultMask says which parts of a snapshot are vault-protected: Vaulted
// holds key/index paths (strings and numbers) of wholly protected values,
// Secrets the decrypted strings, to be found inside derived values too.
//
// Exempt names top-level variables the substring search skips: Ansible's own
// magic variables (role_path, playbook_dir, ...) are never derived from a
// secret, and a secret like a user name that happens to occur in a path
// would otherwise blank it out. Whole-value masking (Vaulted) still applies.
type vaultMask struct {
	Vaulted [][]any
	Secrets []string
	Exempt  map[string]bool
}

// parseSnapshotQuery splits tangsible_snapshot's JSON reply into the
// task_vars object, its vault mask and its variable origins.
func parseSnapshotQuery(raw json.RawMessage) (json.RawMessage, vaultMask, map[string]origin.Origin, bool) {
	var reply struct {
		Vars    json.RawMessage          `json:"vars"`
		Vaulted [][]any                  `json:"vaulted"`
		Secrets []string                 `json:"secrets"`
		Origins map[string]origin.Origin `json:"origins"`
	}
	if json.Unmarshal(raw, &reply) != nil || len(reply.Vars) == 0 {
		return nil, vaultMask{}, nil, false
	}
	mask := vaultMask{Vaulted: reply.Vaulted, Secrets: reply.Secrets}
	for name, o := range reply.Origins {
		if o.Kind == "builtin" {
			if mask.Exempt == nil {
				mask.Exempt = map[string]bool{}
			}
			mask.Exempt[name] = true
		}
	}
	return reply.Vars, mask, reply.Origins, true
}

// maskSnapshot returns vars with every vaulted path replaced by
// vaultPlaceholder and every occurrence of a secret inside any other string
// (case-insensitive) replaced by it too. vars is returned unchanged when
// the mask is empty or vars doesn't parse.
func maskSnapshot(vars json.RawMessage, mask vaultMask) json.RawMessage {
	if len(mask.Vaulted) == 0 && len(mask.Secrets) == 0 {
		return vars
	}
	dec := json.NewDecoder(bytes.NewReader(vars))
	dec.UseNumber()
	var root any
	if dec.Decode(&root) != nil {
		return vars
	}
	for _, path := range mask.Vaulted {
		root = setAtPath(root, path)
	}
	pat := newSecretMasker(mask.Secrets)
	if top, ok := root.(map[string]any); ok {
		for k, v := range top {
			if !mask.Exempt[k] {
				top[k] = replaceSecrets(v, pat)
			}
		}
	} else {
		root = replaceSecrets(root, pat)
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if enc.Encode(root) != nil {
		return vars
	}
	return bytes.TrimRight(out.Bytes(), "\n")
}

// setAtPath replaces the value at path inside node with the placeholder;
// a path that no longer resolves leaves node alone.
func setAtPath(node any, path []any) any {
	if len(path) == 0 {
		return vaultPlaceholder
	}
	switch n := node.(type) {
	case map[string]any:
		key, ok := path[0].(string)
		if !ok {
			return node
		}
		if child, ok := n[key]; ok {
			n[key] = setAtPath(child, path[1:])
		}
	case []any:
		idx, ok := path[0].(float64)
		if !ok || idx < 0 || int(idx) >= len(n) {
			return node
		}
		n[int(idx)] = setAtPath(n[int(idx)], path[1:])
	}
	return node
}

// secretMasker finds secrets inside strings the way ansible-core 2.22's own
// output masking does (design-docs/Data Tagging.md): a secret shorter than
// minMaskedSecretLen is never searched for, one of up to wordOnlyMaxLen
// characters only where it stands as a whole word, longer ones anywhere.
// Matches that overlap or touch form one run (two short secrets side by
// side are masked together); a run is masked when it is long enough
// (wordOnlyMaxLen+1 characters) or has a non-alphanumeric neighbour on both
// ends. Unlike ansible's, matching ignores case.
type secretMasker struct {
	res []*regexp.Regexp
}

func newSecretMasker(secrets []string) *secretMasker {
	m := &secretMasker{}
	for _, s := range secrets {
		if len(s) >= minMaskedSecretLen {
			m.res = append(m.res, regexp.MustCompile("(?i)"+regexp.QuoteMeta(s)))
		}
	}
	if len(m.res) == 0 {
		return nil
	}
	return m
}

func (m *secretMasker) mask(text string) string {
	var spans [][2]int
	for _, re := range m.res {
		for _, loc := range re.FindAllStringIndex(text, -1) {
			spans = append(spans, [2]int{loc[0], loc[1]})
		}
	}
	if len(spans) == 0 {
		return text
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	var out strings.Builder
	last := 0
	for i := 0; i < len(spans); {
		start, end := spans[i][0], spans[i][1]
		for i++; i < len(spans) && spans[i][0] <= end; i++ {
			if spans[i][1] > end {
				end = spans[i][1]
			}
		}
		if end-start > wordOnlyMaxLen || (!alnumBefore(text, start) && !alnumAt(text, end)) {
			out.WriteString(text[last:start])
			out.WriteString(vaultPlaceholder)
			last = end
		}
	}
	out.WriteString(text[last:])
	return out.String()
}

func alnumBefore(text string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(text[:i])
	return i > 0 && (unicode.IsLetter(r) || unicode.IsNumber(r))
}

func alnumAt(text string, i int) bool {
	r, _ := utf8.DecodeRuneInString(text[i:])
	return i < len(text) && (unicode.IsLetter(r) || unicode.IsNumber(r))
}

func replaceSecrets(node any, pat *secretMasker) any {
	if pat == nil {
		return node
	}
	switch n := node.(type) {
	case string:
		return pat.mask(n)
	case map[string]any:
		for k, v := range n {
			n[k] = replaceSecrets(v, pat)
		}
	case []any:
		for i, v := range n {
			n[i] = replaceSecrets(v, pat)
		}
	}
	return node
}
