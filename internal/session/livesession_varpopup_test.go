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

	"code.aw.net/claude/tangsible/internal/uikit"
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
// lookup, vaulted parts inside it masked.
func TestCompositePopupValue(t *testing.T) {
	vars := json.RawMessage(`{"user_info":{"getent_passwd":{"alice":["x","1000","/home/alice"]},"pw":"hunter2hunter2"},"n":3}`)
	masked := maskSnapshot(vars, vaultMask{Secrets: []string{"hunter2hunter2"}})
	if evaluateWatchExpr("user_info", masked).kind != watchResolved {
		t.Error("a dict must resolve")
	}
	val, ok := lookupWatchValue("user_info", masked)
	if !ok || !isWatchComposite(val) {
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

func TestVariablesTextRow(t *testing.T) {
	text, err := uikit.RenderVariablesYAML(json.RawMessage(
		`{"zed":1,"app":{"ports":[80,{"name":"tls","n":443}],"empty":[]},"web":"x"}`),
		map[string]string{"app": "play vars"}, "["+uikit.AnnotationColor+"]"+variablesTabNote+"[-]", "none")
	if err != nil {
		t.Fatal(err)
	}
	plain := strings.Split(plainTabText(text), "\n")
	for expr, want := range map[string]string{
		"app":             "app:",
		"app.ports":       "ports:",
		"app.ports[0]":    "- 80",
		"app.ports[-1].n": "- n: 443",
		"app['empty']":    "empty: []",
		"web":             "web: x",
	} {
		row, ok := variablesTextRow(text, expr)
		if !ok {
			t.Errorf("%s: not found", expr)
			continue
		}
		if got := strings.TrimSpace(plain[row]); !strings.HasPrefix(got, want) {
			t.Errorf("%s: row %d is %q, want prefix %q", expr, row, got, want)
		}
	}
	for _, expr := range []string{"nosuch", "app.nosuch", "app.ports[9]", "zed.x"} {
		if _, ok := variablesTextRow(text, expr); ok {
			t.Errorf("%s: found, want not", expr)
		}
	}
}

func TestFormatWatchValueCompositeIsCut(t *testing.T) {
	res := watchResult{kind: watchResolved, value: map[string]any{"a": []any{1.0, 2.0, 3.0}, "b": "<x>"}}
	if got := formatWatchValue(res, 0); got != `{"a":[1,2,3[],"b":"<x>"}` {
		t.Errorf("uncut (tview-escaped): %s", got)
	}
	if got := formatWatchValue(res, 10); got != `{"a":[1,2…` {
		t.Errorf("cut: %s", got)
	}
}
