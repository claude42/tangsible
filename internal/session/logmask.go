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
	"regexp"
	"sort"
	"strings"
	"sync"

	"code.aw.net/claude/tangsible/internal/runner"
)

// Secrets in saved runs (design-docs/Revisit.md): a capturing run learns the
// decrypted vault values of every task before the task runs
// (tangsible_snapshot, captureSnapshot). They are kept for the life of the
// process and masked in what a generation saves under .tangsible/runs - the
// event stream, the output and stderr - so neither the saved run nor an
// export of it holds them. The rules are the ones the views use
// (secretMasker). A run that was not captured has no list: nothing is masked.
var logSecrets struct {
	mu   sync.Mutex
	seen map[string]bool
}

// registerLogSecrets adds secrets to the ones masked in saved runs. A secret
// seen before changes nothing.
func registerLogSecrets(secrets []string) {
	logSecrets.mu.Lock()
	defer logSecrets.mu.Unlock()
	if logSecrets.seen == nil {
		logSecrets.seen = map[string]bool{}
	}
	changed := false
	for _, s := range secrets {
		if len(s) >= minMaskedSecretLen && !logSecrets.seen[s] {
			logSecrets.seen[s] = true
			changed = true
		}
	}
	if !changed {
		return
	}
	all := make([]string, 0, len(logSecrets.seen))
	for s := range logSecrets.seen {
		all = append(all, s)
	}
	sort.Strings(all)
	runner.SetLogMasks(newLogMasks(all))
}

// newLogMasks builds the masks for secrets.
func newLogMasks(secrets []string) *runner.LogMasks {
	plain := newSecretMasker(secrets)
	if plain == nil {
		return nil
	}
	// A secret in the event stream is JSON-escaped, in either of the two
	// ways encoders do it (a quote as \", a non-ASCII letter as itself or as
	// \uXXXX); a line that holds one of the spellings is decoded, masked
	// string by string and written again.
	var alts []string
	seen := map[string]bool{}
	for _, s := range secrets {
		for _, v := range []string{s, jsonEscaped(s, false), jsonEscaped(s, true)} {
			if !seen[v] {
				seen[v] = true
				alts = append(alts, regexp.QuoteMeta(v))
			}
		}
	}
	detect := regexp.MustCompile("(?i)(" + strings.Join(alts, "|") + ")")
	return &runner.LogMasks{
		Text: plain.mask,
		JSON: func(line string) string { return maskJSONLine(line, plain, detect) },
	}
}

// jsonEscaped is s as it stands inside a JSON string, with non-ASCII
// characters written as \uXXXX when ascii is set.
func jsonEscaped(s string, ascii bool) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	out := strings.TrimSuffix(strings.TrimSuffix(buf.String(), "\n"), "\"")
	out = strings.TrimPrefix(out, "\"")
	if !ascii {
		return out
	}
	var b strings.Builder
	for _, r := range out {
		switch {
		case r < 0x80:
			b.WriteRune(r)
		case r < 0x10000:
			b.WriteString(fmtU(r))
		default:
			r -= 0x10000
			b.WriteString(fmtU(0xD800 + (r >> 10)))
			b.WriteString(fmtU(0xDC00 + (r & 0x3FF)))
		}
	}
	return b.String()
}

func fmtU(r rune) string {
	const hex = "0123456789abcdef"
	return "\\u" + string([]byte{hex[r>>12&0xF], hex[r>>8&0xF], hex[r>>4&0xF], hex[r&0xF]})
}

// maskJSONLine returns line with the secrets masked in every string of the
// JSON value it holds. A line that mentions none is returned as it is, byte
// for byte; one that does is written again by encoding/json (keys sorted),
// or, when it does not parse, masked as plain text.
func maskJSONLine(line string, plain *secretMasker, detect *regexp.Regexp) string {
	if !detect.MatchString(line) {
		return line
	}
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return plain.mask(line)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(replaceSecrets(v, plain)); err != nil {
		return plain.mask(line)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
