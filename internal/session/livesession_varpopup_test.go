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
	"encoding/json"
	"strings"
	"testing"
)

func TestVarPopupValueText(t *testing.T) {
	if got := varPopupValueText(vaultPlaceholder); got != "<vaulted>" {
		t.Errorf("placeholder: %q", got)
	}
	if got := varPopupValueText("hello"); got != `"hello"` {
		t.Errorf("string: %q", got)
	}
	if got := varPopupValueText(float64(8080)); got != "8080" {
		t.Errorf("number: %q", got)
	}
}

// A vaulted value (and a secret inside a derived string) is masked before
// the pop-up evaluates a word, so it can only ever show the placeholder.
func TestVarPopupMasksVaulted(t *testing.T) {
	vars := json.RawMessage(`{"pw":"hunter2hunter2","url":"db://hunter2hunter2@host","plain":"ok"}`)
	masked := maskSnapshot(vars, vaultMask{Vaulted: [][]any{{"pw"}}, Secrets: []string{"hunter2hunter2"}})
	for expr, want := range map[string]string{"pw": "<vaulted>", "url": "db://<vaulted>@host", "plain": `"ok"`} {
		res := evaluateWatchExpr(expr, masked)
		if res.kind != watchResolved {
			t.Fatalf("%s: not resolved", expr)
		}
		got := varPopupValueText(res.value)
		if expr == "url" {
			got = res.value.(string)
		}
		if got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}
}

// A dict or list is found (and shown as indented JSON) by the pop-up's
// lookup, vaulted parts inside it masked; a scalar-only evaluation still
// calls it unavailable.
func TestCompositePopupValue(t *testing.T) {
	vars := json.RawMessage(`{"user_info":{"getent_passwd":{"alice":["x","1000","/home/alice"]},"pw":"hunter2hunter2"},"n":3}`)
	masked := maskSnapshot(vars, vaultMask{Secrets: []string{"hunter2hunter2"}})
	if evaluateWatchExpr("user_info", masked).kind != watchUnavailable {
		t.Error("a dict must stay unavailable to the scalar evaluation")
	}
	val, ok := lookupWatchValue("user_info", masked)
	if !ok || isWatchScalar(val) {
		t.Fatalf("lookup: %v, %v", val, ok)
	}
	text, _ := compositeValueText(val)
	if !strings.Contains(text, `"1000"`) || strings.Contains(text, "hunter2") {
		t.Errorf("value text: %s", text)
	}
	if v, ok := lookupWatchValue("user_info.getent_passwd.alice[2]", masked); !ok || v != "/home/alice" {
		t.Errorf("path lookup: %v, %v", v, ok)
	}
	if _, ok := lookupWatchValue("missing", masked); ok {
		t.Error("an undefined name resolved")
	}
}

func TestCompositeValueTextIsCapped(t *testing.T) {
	list := make([]any, 100)
	text, _ := compositeValueText(list)
	lines := strings.Split(text, "\n")
	if len(lines) != popupCompositeLines || lines[len(lines)-1] != "…" {
		t.Errorf("%d lines, last %q", len(lines), lines[len(lines)-1])
	}
}
