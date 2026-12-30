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

package jinjaeval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"code.aw.net/claude/tangsible/internal/ansiblever"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// The fresh-play route (design-docs/Eval.md): no run has captured the host's
// variables, so a stub play loads them the way a run would - inventory, group
// and host vars, the role's defaults and vars - and ansible evaluates the
// expression in it.

// Options says where to evaluate.
type Options struct {
	Host string
	// Rest is the screen's passthrough arguments (-i, -e, ...); the targeting
	// ones (-t, --skip-tags, -l) are dropped.
	Rest []string
	// PlaybookDir is the project's directory: the stub lives there when it can,
	// so a lookup relative to the playbook finds the project.
	PlaybookDir string
	// RoleContext writes the play's `vars:`/`vars_files:` of a role (the
	// template verb's WriteRoleContext of a path inside the role); nil for none.
	RoleContext func(b *strings.Builder)
	// ExtraVars is a JSON file of variables handed to the play (--extra-vars
	// @file) before the expression's own: a task's captured snapshot, which
	// also holds its facts, so nothing is gathered.
	ExtraVars string
}

// Result is the answer: Value as ansible computed it (vaulted values in
// clear), Redacted the same expression through debug, where ansible hides
// them; nil when that task gave nothing.
type Result struct {
	Value    json.RawMessage
	Redacted json.RawMessage
}

const (
	evalTaskName  = "tangsible eval"         // debug: the value, vaulted parts redacted
	plainTaskName = "tangsible eval (plain)" // template: the value in clear, only when something was redacted
	jsonPrefix    = "J"                      // keeps ansible from reading the JSON text back into a value
	exprVar       = "tangsible_eval_expr"
	factCanary    = "ansible_architecture" // a gathered fact, as host.FactCacheCanaryKey
)

// Run evaluates expr for o.Host.
func Run(expr string, o Options) (Result, error) {
	if err := checkAnsible(); err != nil {
		return Result{}, err
	}
	clean, err := Clean(expr)
	if err != nil {
		return Result{}, err
	}
	tpl := "{{ (" + clean + ") | to_json }}"
	rest := config.ParsePassthroughArgs(o.Rest).Rest

	// Facts: an expression that may use them gets them from the user's fact
	// cache, else from ours, else the play gathers them (into ours, so the
	// next evaluation finds them). Which of the three is decided once per host
	// (about 0.3 s per check) - typing "eval " already does it (Prefetch).
	if !MentionsFacts(clean) || o.ExtraVars != "" {
		return runBoth(tpl, clean, o, rest, nil, nil, false, "")
	}
	p := planFor(o.Host, rest)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.decide(o.Host, rest)
	res, err := runBoth(tpl, clean, o, rest, p.env, p.scratch, p.gather, p.note)
	if err == nil {
		p.gather = false
	}
	return res, err
}

// runBoth is the quick run and, when ansible redacted a vaulted value in it,
// the run that gets the value in clear.
func runBoth(tpl, expr string, o Options, rest, env, scratch []string, gather bool, note string) (Result, error) {
	res, needPlain, err := runStub(tpl, expr, o, rest, env, scratch, gather, note, false)
	if err != nil || !needPlain {
		return res, err
	}
	plain, _, err := runStub(tpl, expr, o, rest, env, scratch, false, "", true)
	if err != nil {
		return Result{}, err
	}
	res.Value = plain.Value
	return res, nil
}

// gatherNote is the sentence that tells why host's facts are missing, from the
// events of a play that gathered them: "" when the gather went through.
func gatherNote(results map[string]json.RawMessage, host string) string {
	for _, ev := range []string{"v2_runner_on_unreachable", "v2_runner_on_failed"} {
		if raw, ok := results["Gathering Facts\x00"+ev]; ok {
			var r struct {
				Msg string `json:"msg"`
			}
			_ = json.Unmarshal(raw, &r)
			return fmt.Sprintf(" (the facts of %s could not be gathered: %s)", host, CleanError(r.Msg))
		}
	}
	return ""
}

// factPlan says where a host's facts come from: env and scratch are the private
// cache's (nil: the user's own cache has them, or none is wanted), gather that
// the next evaluation has to gather them itself.
type factPlan struct {
	mu      sync.Mutex
	decided bool
	env     []string
	scratch []string
	gather  bool
	note    string // why a gather done ahead (Prefetch) found nothing
}

var factPlans sync.Map // "host\x00rest" -> *factPlan

func planFor(host string, rest []string) *factPlan {
	v, _ := factPlans.LoadOrStore(host+"\x00"+strings.Join(rest, "\x00"), &factPlan{})
	return v.(*factPlan)
}

// decide fills the plan in; the caller holds p.mu.
func (p *factPlan) decide(host string, rest []string) {
	if p.decided {
		return
	}
	p.decided = true
	if factsCached(host, rest, nil) {
		return
	}
	if dir, env := privateFactCache(); dir != "" {
		p.env, p.scratch = env, []string{dir}
		p.gather = !factsCached(host, rest, env)
	}
}

// runStub runs the stub play once. Without plain it is the quick one (debug):
// when ansible redacted something, the result says so (needPlain) and holds the
// redacted JSON; plain runs the template module, the one that writes vaulted
// values in clear, and returns the value from its file.
func runStub(tpl, expr string, o Options, rest, env, scratch []string, gather bool, priorNote string, plain bool) (res Result, needPlain bool, err error) {
	tmpDir, err := os.MkdirTemp("", "tangsible-eval-*")
	if err != nil {
		return Result{}, false, err
	}
	defer os.RemoveAll(tmpDir)
	tplPath := filepath.Join(tmpDir, "expr.j2")
	outPath := filepath.Join(tmpDir, "output")
	varsPath := filepath.Join(tmpDir, "expr.json")
	if err := os.WriteFile(tplPath, []byte(tpl), 0o600); err != nil {
		return Result{}, false, err
	}
	exprJSON, _ := json.Marshal(map[string]string{exprVar: jsonPrefix + "{{ (" + expr + ") | to_json }}"})
	if err := os.WriteFile(varsPath, exprJSON, 0o600); err != nil {
		return Result{}, false, err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "- hosts: %s\n", o.Host)
	b.WriteString("  ignore_unreachable: true\n")
	fmt.Fprintf(&b, "  gather_facts: %t\n", gather)
	if o.RoleContext != nil {
		o.RoleContext(&b)
	}
	b.WriteString("  tasks:\n")
	// connection: local, not just delegate_to: an inventory entry literally named
	// localhost gets ssh otherwise (see the Resolved tab's stub). debug is quick
	// (a plugin) but ansible redacts vaulted values in its result; template (a
	// module, about half a second more) writes them in clear, so it runs only
	// when debug reports a redaction.
	if plain {
		fmt.Fprintf(&b, "    - name: %s\n      delegate_to: localhost\n      connection: local\n", plainTaskName)
		fmt.Fprintf(&b, "      ansible.builtin.template:\n        src: %s\n        dest: %s\n", tplPath, outPath)
	} else {
		fmt.Fprintf(&b, "    - name: %s\n      delegate_to: localhost\n      connection: local\n", evalTaskName)
		fmt.Fprintf(&b, "      ansible.builtin.debug:\n        msg: \"{{ %s }}\"\n", exprVar)
	}

	stubPath := filepath.Join(tmpDir, "stub.yml")
	if o.PlaybookDir != "" {
		if f, err := os.CreateTemp(o.PlaybookDir, ".tangsible-eval-*.yml"); err == nil {
			stubPath = f.Name()
			f.Close()
			defer os.Remove(stubPath)
		}
	}
	if err := os.WriteFile(stubPath, []byte(b.String()), 0o600); err != nil {
		return Result{}, false, err
	}

	args := append([]string{}, rest...)
	if o.ExtraVars != "" {
		args = append(args, "--extra-vars", "@"+o.ExtraVars)
	}
	args = append(args, "--extra-vars", "@"+varsPath)
	cmd, err := runner.NewToolCommand("ansible-playbook", args, runner.ToolOptions{
		Playbook: stubPath, Scratch: append([]string{tmpDir}, scratch...), Plugin: true, Env: env,
	})
	if err != nil {
		return Result{}, false, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, runErr := cmd.Output()

	results := scanResults(out, o.Host)

	note := ""
	if gather {
		note = gatherNote(results, o.Host)
	}
	if note == "" {
		note = priorNote
	}
	for _, name := range []string{evalTaskName, plainTaskName} {
		if raw, ok := results[name+"\x00v2_runner_on_failed"]; ok {
			var r struct {
				Msg string `json:"msg"`
			}
			_ = json.Unmarshal(raw, &r)
			return Result{}, false, errors.New(CleanError(r.Msg) + note)
		}
	}
	if raw, ok := results[evalTaskName+"\x00v2_runner_on_unreachable"]; ok {
		var r struct {
			Msg string `json:"msg"`
		}
		_ = json.Unmarshal(raw, &r)
		return Result{}, false, fmt.Errorf("host %s is unreachable: %s", o.Host, CleanError(r.Msg))
	}
	if plain {
		if _, ok := results[plainTaskName+"\x00v2_runner_on_ok"]; !ok {
			return Result{}, false, errors.New("ansible did not run the evaluation" + note)
		}
		content, err := os.ReadFile(outPath)
		if err != nil {
			return Result{}, false, fmt.Errorf("ansible reported success but the value could not be read: %w", err)
		}
		value := strings.TrimSpace(string(content))
		if o.PlaybookDir != "" && stubPath != filepath.Join(tmpDir, "stub.yml") {
			value = strings.ReplaceAll(value, tmpDir, o.PlaybookDir)
		}
		if !json.Valid([]byte(value)) {
			return Result{}, false, fmt.Errorf("ansible's answer could not be read: %s", truncate(value, 200))
		}
		return Result{Value: json.RawMessage(value)}, false, nil
	}
	raw, ok := results[evalTaskName+"\x00v2_runner_on_ok"]
	if !ok {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" && runErr != nil {
			msg = execerr.Fallback("ansible-playbook", runErr)
		}
		if msg == "" {
			msg = fmt.Sprintf("no result reported for host %q", o.Host)
		}
		return Result{}, false, errors.New(CleanError(msg))
	}
	var r struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(raw, &r) != nil || !strings.HasPrefix(r.Msg, jsonPrefix) {
		return Result{}, false, fmt.Errorf("ansible's answer could not be read: %s", truncate(r.Msg, 200))
	}
	redactedJSON := strings.TrimPrefix(r.Msg, jsonPrefix)
	if !strings.Contains(redactedJSON, redacted) {
		// Nothing was vaulted: debug's answer is the value.
		if !json.Valid([]byte(redactedJSON)) {
			return Result{}, false, fmt.Errorf("ansible's answer could not be read: %s", truncate(redactedJSON, 200))
		}
		return Result{Value: json.RawMessage(redactedJSON)}, false, nil
	}
	res = Result{Redacted: json.RawMessage(redactedJSON)}
	if !json.Valid([]byte(redactedJSON)) {
		res.Redacted = json.RawMessage(`"` + redacted + `"`) // redaction broke the JSON: all of it is secret
	}
	return res, true, nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// Shown and Copied are the two texts of a result: the value with its vaulted
// parts masked, and as it is.
func (r Result) Shown() (string, error)  { return MaskedText(r.Value, r.Redacted) }
func (r Result) Copied() (string, error) { return Text(r.Value) }

// privateFactCache is a fact cache of ours (a jsonfile cache in the user's
// cache directory) for the hosts whose facts nothing else has cached: a gather
// done in one evaluation, or ahead of it (Prefetch), is found by the next.
func privateFactCache() (dir string, env []string) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", nil
	}
	dir = filepath.Join(base, "tangsible", "eval-facts")
	if os.MkdirAll(dir, 0o700) != nil {
		return "", nil
	}
	return dir, []string{
		"ANSIBLE_CACHE_PLUGIN=jsonfile", "ANSIBLE_CACHE_PLUGIN_CONNECTION=" + dir,
		"ANSIBLE_FACT_CACHING=jsonfile", "ANSIBLE_FACT_CACHING_CONNECTION=" + dir,
	}
}

// factsCached says whether ansible finds gathered facts for host (through the
// fact cache, which feeds them in as host variables) with env added.
func factsCached(host string, rest, env []string) bool {
	cmd, err := runner.NewToolCommand("ansible-inventory", append([]string{"--host", host}, rest...), runner.ToolOptions{NoHosts: true, Env: env, Scratch: cacheScratch(env)})
	if err != nil {
		return false
	}
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	var vars map[string]json.RawMessage
	if json.Unmarshal(out, &vars) != nil {
		return false
	}
	_, ok := vars[factCanary]
	return ok
}

func cacheScratch(env []string) []string {
	for _, e := range env {
		if dir, ok := strings.CutPrefix(e, "ANSIBLE_CACHE_PLUGIN_CONNECTION="); ok {
			return []string{dir}
		}
	}
	return nil
}

// Prefetch decides where host's facts come from and gathers them in the
// background when nothing has them cached, so they are there by the time an
// expression that needs them is typed. Once per host and arguments (later calls
// find the plan made).
func Prefetch(o Options) {
	if checkAnsible() != nil {
		return
	}
	rest := config.ParsePassthroughArgs(o.Rest).Rest
	p := planFor(o.Host, rest)
	go func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.decide(o.Host, rest)
		if !p.gather {
			return
		}
		tmpDir, err := os.MkdirTemp("", "tangsible-eval-*")
		if err != nil {
			return
		}
		defer os.RemoveAll(tmpDir)
		stub := filepath.Join(tmpDir, "stub.yml")
		play := fmt.Sprintf("- hosts: %s\n  ignore_unreachable: true\n  gather_facts: true\n  tasks: []\n", o.Host)
		if os.WriteFile(stub, []byte(play), 0o600) != nil {
			return
		}
		cmd, err := runner.NewToolCommand("ansible-playbook", rest, runner.ToolOptions{
			Playbook: stub, Scratch: append([]string{tmpDir}, p.scratch...), Env: p.env, Plugin: true,
		})
		if err != nil {
			return
		}
		cmd2 := cmd
		out, err := cmd2.Output()
		if err != nil {
			return
		}
		p.gather = false
		p.note = gatherNote(scanResults(out, o.Host), o.Host)
	}()
}

// ForScreen is what a standalone screen hands its command line (switchline's
// Eval and Prefetch): the fresh-play route for the host hostFn names when
// ":eval" runs ("" = the first host of the inventory, the one `tangsible
// template` picks), with the variables of the role roleFn names a path in.
// Either may be nil.
func ForScreen(hostFn func() string, rest []string, playbookDir string, roleFn func() func(b *strings.Builder)) (
	eval func(expr string) ([]uikit.EvalLine, func() (string, string, error), error), prefetch func()) {
	host := func() (string, error) {
		if hostFn != nil {
			if h := hostFn(); h != "" {
				return h, nil
			}
		}
		hosts, err := inventory.ListInventoryHosts(rest)
		if err != nil {
			return "", err
		}
		if len(hosts) == 0 {
			return "", errors.New("the inventory has no hosts")
		}
		return hosts[0], nil
	}
	options := func(h string) Options {
		o := Options{Host: h, Rest: rest, PlaybookDir: playbookDir}
		if roleFn != nil {
			o.RoleContext = roleFn()
		}
		return o
	}
	eval = func(expr string) ([]uikit.EvalLine, func() (string, string, error), error) {
		named, expr := switchcmd.SplitEvalHost(expr)
		if _, err := Clean(expr); err != nil {
			return nil, nil, err
		}
		// The host is read now, on the event loop; the evaluation runs elsewhere.
		if named == "" && hostFn != nil {
			named = hostFn()
		}
		header := []uikit.EvalLine{{Text: ":eval " + expr, Color: uikit.KeyHighlightColor}, {}}
		return header, func() (string, string, error) {
			h := named
			if h == "" {
				var err error
				if h, err = host(); err != nil {
					return "", "", err
				}
			}
			res, err := Run(expr, options(h))
			if err != nil {
				return "", "", err
			}
			shown, err := res.Shown()
			if err != nil {
				return "", "", err
			}
			copied, err := res.Copied()
			return "on " + h + "\n\n" + shown, copied, err
		}, nil
	}
	prefetch = func() {
		var named string
		if hostFn != nil {
			named = hostFn()
		}
		go func() {
			h := named
			if h == "" {
				var err error
				if h, err = host(); err != nil {
					return
				}
			}
			Prefetch(options(h))
		}()
	}
	return eval, prefetch
}

// ProjectDir is the directory the stub play should live in, so that
// playbook_dir and relative lookups are the user's: the playbook's directory,
// else the current one.
func ProjectDir(playbook string) string {
	if playbook != "" {
		if abs, err := filepath.Abs(playbook); err == nil {
			if st, err := os.Stat(filepath.Dir(abs)); err == nil && st.IsDir() {
				return filepath.Dir(abs)
			}
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return ""
}

// scanResults reads the events of a run (mixed stdout) into host's results by
// "task name\x00event".
func scanResults(out []byte, host string) map[string]json.RawMessage {
	results := map[string]json.RawMessage{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var ev playbook.RawEvent
		if json.Unmarshal([]byte(strings.TrimSpace(sc.Text())), &ev) != nil || ev.Task == nil {
			continue
		}
		switch ev.Event {
		case "v2_runner_on_ok", "v2_runner_on_failed", "v2_runner_on_unreachable":
			if raw, ok := ev.Hosts[host]; ok {
				results[ev.Task.Name+"\x00"+ev.Event] = raw
			}
		}
	}
	return results
}

var (
	versionOnce sync.Once
	versionErr  error
)

// checkAnsible refuses an ansible-core older than ansiblever.MinEval: its
// debug task prints vaulted values in clear, and eval shows what debug says.
// The one that counts is the one eval runs under (the EE image, if any), asked
// once per process. A version that cannot be read is let through.
func checkAnsible() error {
	versionOnce.Do(func() {
		cmd, err := runner.NewToolCommand("ansible-playbook", []string{"--version"}, runner.ToolOptions{NoHosts: true})
		if err != nil {
			return
		}
		out, _ := cmd.Output()
		versionErr = versionError(string(out))
	})
	return versionErr
}

// versionError is the refusal for the output of "ansible-playbook --version",
// nil when eval may run.
func versionError(out string) error {
	if ansiblever.AtLeast(out, ansiblever.MinEval) {
		return nil
	}
	return fmt.Errorf("eval needs ansible-core 2.%d or newer; this is %s", ansiblever.MinEval, ansiblever.Core(out))
}
