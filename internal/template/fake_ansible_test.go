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

package template

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeBin installs a shell script named name at the front of PATH (and
// points the callback plugin's extraction cache at a temp dir), so code that
// shells out to ansible-playbook/ansible-inventory runs against canned
// output instead of a real ansible.
func fakeBin(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
}

const inventoryJSON = `{"_meta":{"hostvars":{}},"all":{"children":["web"]},"web":{"hosts":["h1","h2"]}}`

func TestRenderTemplate_OKReadsTheRenderedFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	args := filepath.Join(t.TempDir(), "args")
	os.WriteFile(out, []byte("rendered!\n"), 0o600)
	fakeBin(t, "ansible-playbook", `echo "$@" > `+args+`
echo '{"_event":"v2_runner_on_ok","hosts":{"h1":{"changed":true}}}'`)

	res, err := RenderTemplate(context.Background(), "/stub.yml", out, "h1", []string{"-e", "x=1"})
	if err != nil || res.Failed || res.Content != "rendered!\n" {
		t.Fatalf("got %+v, %v", res, err)
	}
	got, _ := os.ReadFile(args)
	if strings.TrimSpace(string(got)) != "/stub.yml --limit h1 -e x=1" {
		t.Errorf("args = %q: must be stub, --limit host, then the passthrough args", got)
	}
}

func TestRenderTemplate_TaskFailureIsAResultNotAnError(t *testing.T) {
	fakeBin(t, "ansible-playbook", `echo '{"_event":"v2_runner_on_failed","hosts":{"h1":{"failed":true,"msg":"AnsibleUndefinedVariable: foo is undefined"}}}'
exit 2`)
	res, err := RenderTemplate(context.Background(), "/stub.yml", "/nonexistent/out", "h1", nil)
	if err != nil || !res.Failed || !strings.Contains(res.ErrMsg, "foo is undefined") {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestRenderTemplate_UnreachableHostIsAFailedResult(t *testing.T) {
	fakeBin(t, "ansible-playbook", `echo '{"_event":"v2_runner_on_unreachable","hosts":{"h1":{"unreachable":true,"msg":"no route"}}}'`)
	res, err := RenderTemplate(context.Background(), "/stub.yml", "/nonexistent/out", "h1", nil)
	if err != nil || !res.Failed {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestRenderTemplate_SuccessButUnreadableOutput(t *testing.T) {
	fakeBin(t, "ansible-playbook", `echo '{"_event":"v2_runner_on_ok","hosts":{"h1":{}}}'`)
	res, err := RenderTemplate(context.Background(), "/stub.yml", filepath.Join(t.TempDir(), "gone"), "h1", nil)
	if err != nil || !res.Failed || !strings.Contains(res.ErrMsg, "couldn't be read") {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestRenderTemplate_OnlyTheNamedHostsEventCounts(t *testing.T) {
	fakeBin(t, "ansible-playbook", `echo '{"_event":"v2_runner_on_ok","hosts":{"other":{}}}'`)
	_, err := RenderTemplate(context.Background(), "/stub.yml", "/x", "h1", nil)
	if err == nil || !strings.Contains(err.Error(), `no result reported for host "h1"`) {
		t.Errorf("err = %v", err)
	}
}

func TestRenderTemplate_PreflightFailureSurfacesStderr(t *testing.T) {
	fakeBin(t, "ansible-playbook", `echo "ERROR! the inventory is broken" >&2; exit 4`)
	_, err := RenderTemplate(context.Background(), "/stub.yml", "/x", "h1", nil)
	if err == nil || !strings.Contains(err.Error(), "the inventory is broken") {
		t.Errorf("err = %v", err)
	}
}

func TestRenderTemplate_MissingBinary(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	_, err := RenderTemplate(context.Background(), "/stub.yml", "/x", "h1", nil)
	if err == nil || !strings.Contains(err.Error(), "ansible-playbook not found") {
		t.Errorf("err = %v", err)
	}
}

func TestRenderTemplate_CancelStopsTheRender(t *testing.T) {
	fakeBin(t, "ansible-playbook", `exec sleep 30`)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := RenderTemplate(ctx, "/stub.yml", "/x", "h1", nil)
		done <- err
	}()
	cancel()
	if err := <-done; err == nil {
		t.Error("a cancelled render with no result must be an error")
	}
}

func TestResolveHostTokens_ViaInventory(t *testing.T) {
	fakeBin(t, "ansible-inventory", "echo '"+inventoryJSON+"'")
	got, err := ResolveHostTokens([]string{"web"}, nil)
	if err != nil || strings.Join(got, ",") != "h1,h2" {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := ResolveHostTokens([]string{"nope"}, nil); err == nil {
		t.Error("an unknown token must be an error")
	}
}

func TestResolveHostTokens_InventoryFailure(t *testing.T) {
	fakeBin(t, "ansible-inventory", `echo "boom" >&2; exit 1`)
	if _, err := ResolveHostTokens([]string{"web"}, nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

func TestRemoveScratchDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "scratch")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "out"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(dir, "stub-1.yml"), []byte("x"), 0o600)
	removeScratchDir(dir)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("scratch dir survived: %v", err)
	}
	removeScratchDir(dir) // already gone: no panic, no hang
}

// A write after the directory is gone must fail instead of recreating it:
// that is what keeps an interrupted render from leaking its output file.
func TestScratchDirGoneMeansLateWriteFails(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "scratch")
	os.MkdirAll(dir, 0o700)
	removeScratchDir(dir)
	if err := os.WriteFile(filepath.Join(dir, "out"), []byte("late"), 0o600); err == nil {
		t.Error("late write into a removed scratch dir succeeded")
	}
}

// captureStderr runs f with os.Stderr redirected, returning what it wrote.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, _ := os.Pipe()
	old := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = old }()
	f()
	w.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return b.String()
}

func TestRunTemplateVerb_FailuresBeforeTheTUI(t *testing.T) {
	tmpl := filepath.Join(t.TempDir(), "t.j2")
	os.WriteFile(tmpl, []byte("hi"), 0o600)
	cwd, _ := os.Getwd()
	t.Chdir(t.TempDir()) // no project config
	defer os.Chdir(cwd)

	cases := []struct {
		name string
		args []string
		inv  string // ansible-inventory script; "" = none installed
		code int
		msg  string
	}{
		{"no arguments", nil, "", 2, ""},
		{"template missing", []string{"/nonexistent.j2"}, "", 1, "couldn't read template"},
		{"inventory fails", []string{tmpl}, `echo nope >&2; exit 1`, 1, "couldn't resolve a host"},
		{"empty inventory", []string{tmpl}, `echo '{"_meta":{"hostvars":{}},"all":{"children":[]}}'`, 1, "no hosts found"},
		{"unknown host", []string{tmpl, "ghost"}, "echo '" + inventoryJSON + "'", 1, "not a known host or group"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.inv != "" {
				fakeBin(t, "ansible-inventory", c.inv)
			}
			var code int
			msg := captureStderr(t, func() { code = RunTemplateVerb(c.args) })
			if code != c.code || !strings.Contains(msg, c.msg) {
				t.Errorf("code %d (want %d), stderr %q (want %q)", code, c.code, msg, c.msg)
			}
		})
	}
}

func TestRunTemplateVerb_ManyHostsNeedConfirmation(t *testing.T) {
	tmpl := filepath.Join(t.TempDir(), "t.j2")
	os.WriteFile(tmpl, []byte("hi"), 0o600)
	t.Chdir(t.TempDir())
	var hosts []string
	for i := 0; i < 11; i++ { // the default limit is 10
		hosts = append(hosts, `"h`+string(rune('a'+i))+`"`)
	}
	fakeBin(t, "ansible-inventory", `echo '{"_meta":{"hostvars":{}},"all":{"children":["g"]},"g":{"hosts":[`+strings.Join(hosts, ",")+`]}}'`)

	in, w, _ := os.Pipe()
	w.WriteString("n\n")
	w.Close()
	oldIn := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = oldIn }()

	var code int
	msg := captureStderr(t, func() { code = RunTemplateVerb([]string{tmpl, "g"}) })
	if code != 0 || !strings.Contains(msg, "cancelled") {
		t.Errorf("declining must cancel with exit 0: code %d, stderr %q", code, msg)
	}
}

// eventFile writes one ansible-playbook event line to a file the fake
// scripts below cat (shell quoting of JSON holding single quotes is a trap).
func eventFile(t *testing.T, event string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "event")
	if err := os.WriteFile(path, []byte(event+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func failedEvent(msg string) string {
	b, _ := json.Marshal(map[string]any{"_event": "v2_runner_on_failed", "hosts": map[string]any{"h1": map[string]any{"failed": true, "msg": msg}}})
	return string(b)
}

const okEvent = `{"_event":"v2_runner_on_ok","hosts":{"h1":{}}}`

// tolerantFake installs a fake ansible-playbook for RenderTemplateTolerant:
// a render of the original stub reports firstEvent and fails; a render of the
// stub for the rewritten copy (its src is a .tangsible-undefined-* file)
// saves that copy to savedCopy and reports retryEvent. Every call is logged
// to calls.
func tolerantFake(t *testing.T, firstEvent, retryEvent, calls, savedCopy string) {
	t.Helper()
	first, retry := eventFile(t, firstEvent), eventFile(t, retryEvent)
	fakeBin(t, "ansible-playbook", `echo "$1" >> `+calls+`
case "$(cat "$1")" in
*tangsible-undefined-*)
	src=$(sed -n 's/.*src: //p' "$1")
	cp "$src" `+savedCopy+`
	cat `+retry+`
	;;
*)
	cat `+first+`
	exit 2
	;;
esac`)
}

func writeTemplate(t *testing.T, content string) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, "t.j2")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

func TestRenderTemplateTolerant_UndefinedVariableIsShownNotFatal(t *testing.T) {
	dir, tpl := writeTemplate(t, "port = {{ http_port }}\n")
	calls := filepath.Join(t.TempDir(), "calls")
	saved := filepath.Join(t.TempDir(), "saved")
	out := filepath.Join(t.TempDir(), "out")
	os.WriteFile(out, []byte("port = {{ http_port }}\n"), 0o600)
	tolerantFake(t, failedEvent("Task failed: 'http_port' is undefined"), okEvent, calls, saved)

	stub, err := WriteTemplateStub(tpl, out)
	if err != nil {
		t.Fatal(err)
	}
	res, err := RenderTemplateTolerant(context.Background(), tpl, stub, out, "h1", nil)
	if err != nil || res.Failed || res.Undefined != 1 {
		t.Fatalf("got %+v, %v", res, err)
	}
	if !strings.Contains(res.Content, "{{ http_port }}") {
		t.Errorf("content = %q", res.Content)
	}
	// The rewritten copy is what was rendered, and it is gone afterwards.
	copyText, _ := os.ReadFile(saved)
	if !strings.Contains(string(copyText), "default(") {
		t.Errorf("the rendered copy wasn't rewritten: %q", copyText)
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, ".tangsible-*")); len(entries) != 0 {
		t.Errorf("temporary copy left behind: %v", entries)
	}
	if orig, _ := os.ReadFile(tpl); string(orig) != "port = {{ http_port }}\n" {
		t.Errorf("the template itself was changed: %q", orig)
	}
	if n := strings.Count(readFile(t, calls), "\n"); n != 2 {
		t.Errorf("ansible-playbook ran %d times, want 2 (original, then the rewrite)", n)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, _ := os.ReadFile(path)
	return string(b)
}

func TestRenderTemplateTolerant_OriginalErrorWhenTheRewriteFailsToo(t *testing.T) {
	_, tpl := writeTemplate(t, "{% if http_port %}x{% endif %}\n")
	calls := filepath.Join(t.TempDir(), "calls")
	out := filepath.Join(t.TempDir(), "out")
	// The rewrite fails with the same name again (a statement can't be
	// rescued): the user must get the first, real error.
	tolerantFake(t, failedEvent("Task failed: 'http_port' is undefined"), failedEvent("Task failed: 'http_port' is undefined"), calls, filepath.Join(t.TempDir(), "saved"))
	stub, _ := WriteTemplateStub(tpl, out)

	res, err := RenderTemplateTolerant(context.Background(), tpl, stub, out, "h1", nil)
	if err != nil || !res.Failed || !strings.Contains(res.ErrMsg, "'http_port' is undefined") || res.Undefined != 0 {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestRenderTemplateTolerant_KeepsRetryingWithNewNames(t *testing.T) {
	// The rewrite reports a *different* undefined name: that's progress, so
	// it is rendered again (with that name's expressions kept verbatim).
	_, tpl := writeTemplate(t, "{{ a ~ b }}\n")
	calls := filepath.Join(t.TempDir(), "calls")
	out := filepath.Join(t.TempDir(), "out")
	count := filepath.Join(t.TempDir(), "count")
	first := eventFile(t, failedEvent("Task failed: 'a' is undefined"))
	other := eventFile(t, failedEvent("Task failed: 'other' is undefined"))
	good := eventFile(t, okEvent)
	fakeBin(t, "ansible-playbook", `echo "$1" >> `+calls+`
case "$(cat "$1")" in
*tangsible-undefined-*)
	echo x >> `+count+`
	if [ "$(wc -l < `+count+`)" -lt 2 ]; then
		cat `+other+`; exit 2
	fi
	cat `+good+`
	;;
*)
	cat `+first+`; exit 2
	;;
esac`)
	os.WriteFile(out, []byte("{{ a ~ b }}\n"), 0o600)
	stub, _ := WriteTemplateStub(tpl, out)

	res, err := RenderTemplateTolerant(context.Background(), tpl, stub, out, "h1", nil)
	if err != nil || res.Failed || res.Undefined != 1 {
		t.Fatalf("got %+v, %v", res, err)
	}
	if n := strings.Count(readFile(t, calls), "\n"); n != 3 {
		t.Errorf("ansible-playbook ran %d times, want 3", n)
	}
}

func TestRenderTemplateTolerant_OtherFailuresAreNotRetried(t *testing.T) {
	_, tpl := writeTemplate(t, "{{ 1 + }}\n")
	calls := filepath.Join(t.TempDir(), "calls")
	out := filepath.Join(t.TempDir(), "out")
	tolerantFake(t, failedEvent("Task failed: unexpected end of print statement"), okEvent, calls, filepath.Join(t.TempDir(), "saved"))
	stub, _ := WriteTemplateStub(tpl, out)

	res, err := RenderTemplateTolerant(context.Background(), tpl, stub, out, "h1", nil)
	if err != nil || !res.Failed || !strings.Contains(res.ErrMsg, "unexpected end") {
		t.Fatalf("got %+v, %v", res, err)
	}
	if n := strings.Count(readFile(t, calls), "\n"); n != 1 {
		t.Errorf("ansible-playbook ran %d times, want 1 (no retry)", n)
	}
}

func TestRenderTemplateTolerant_SuccessIsLeftAlone(t *testing.T) {
	dir, tpl := writeTemplate(t, "plain\n")
	out := filepath.Join(t.TempDir(), "out")
	os.WriteFile(out, []byte("plain\n"), 0o600)
	fakeBin(t, "ansible-playbook", `echo '`+okEvent+`'`)
	stub, _ := WriteTemplateStub(tpl, out)

	res, err := RenderTemplateTolerant(context.Background(), tpl, stub, out, "h1", nil)
	if err != nil || res.Failed || res.Undefined != 0 || res.Content != "plain\n" {
		t.Fatalf("got %+v, %v", res, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("a successful render must not create files next to the template: %v", entries)
	}
}

func TestRenderTemplateTolerant_ReadOnlyDirectoryFallsBackToTheError(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir, tpl := writeTemplate(t, "{{ a }}\n")
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	out := filepath.Join(t.TempDir(), "out")
	calls := filepath.Join(t.TempDir(), "calls")
	tolerantFake(t, failedEvent("Task failed: 'a' is undefined"), okEvent, calls, filepath.Join(t.TempDir(), "saved"))
	stub, _ := WriteTemplateStub(tpl, out)

	res, err := RenderTemplateTolerant(context.Background(), tpl, stub, out, "h1", nil)
	if err != nil || !res.Failed || !strings.Contains(res.ErrMsg, "'a' is undefined") {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestKeepFor(t *testing.T) {
	if keepFor(nil) != nil {
		t.Error("no names must keep nothing")
	}
	keep := keepFor(map[string]bool{"a": true})
	for expr, want := range map[string]bool{
		"a ~ b":                        true,
		"hostvars[a].x":                true,
		"b":                            false,
		"abc":                          false, // a different name
		"a | default('x')":             false, // handles it itself
		"a | d('x')":                   false,
		"a is defined":                 false,
		"x if a is not defined else y": false,
	} {
		if got := keep(expr); got != want {
			t.Errorf("keep(%q) = %v, want %v", expr, got, want)
		}
	}
}

func TestRenderedText(t *testing.T) {
	in := "a [b] " + "{{ x['k'] }}" + " z"
	got := renderedText(in)
	if !strings.Contains(got, "::u]{{ x[\"k\"] }}") && !strings.Contains(got, "::u]{{ x['k'[] }}") {
		// tview.Escape turns "[k]"-looking brackets into "[k[]"; accept its form.
		if !strings.Contains(got, "::u]") || !strings.Contains(got, "{{ x[") {
			t.Errorf("marked text not styled: %q", got)
		}
	}
	if strings.ContainsAny(got, "") {
		t.Errorf("marker characters leaked into the view text: %q", got)
	}
	if !strings.HasPrefix(got, "a [b[] ") {
		t.Errorf("plain text must stay escaped: %q", got)
	}
}
