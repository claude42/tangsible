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

package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderPackages(t *testing.T) {
	got := renderPackages("", map[string]interface{}{
		"zsh": []interface{}{map[string]interface{}{"version": "5.9"}},
		"linux-image": []interface{}{
			map[string]interface{}{"version": "6.1", "release": "1"},
			map[string]interface{}{"version": "6.12"},
		},
	})
	if !strings.Contains(got, "2 packages") || !strings.Contains(got, "6.1-1, 6.12") || strings.Index(got, "linux-image") > strings.Index(got, "zsh") {
		t.Errorf("got %q", got)
	}
	if got := renderPackages("", nil); !strings.Contains(got, "No packages") {
		t.Errorf("empty: %q", got)
	}
}

func TestRenderServices_RunningFirst(t *testing.T) {
	got := renderServices("", map[string]interface{}{
		"a.service": map[string]interface{}{"state": "stopped", "status": "disabled"},
		"z.service": map[string]interface{}{"state": "running", "status": "enabled"},
	})
	if !strings.Contains(got, "2 services, 1 running") || strings.Index(got, "z.service") > strings.Index(got, "a.service") {
		t.Errorf("got %q", got)
	}
}

func TestFetchHostExtraFacts_LiveAndCacheAndSkip(t *testing.T) {
	t.Cleanup(CleanupExtraStubs)
	live := `echo '{"_event":"v2_runner_on_ok","hosts":{"h1":{"ansible_facts":{"services":{"sshd.service":{"state":"running","status":"enabled"}}}}}}'`
	fakeBin(t, map[string]string{"ansible-inventory": `exit 1`, "ansible-playbook": live})
	got, err := FetchHostExtraFacts(servicesKind, "h1", nil, false)
	if err != nil || !strings.Contains(got, "sshd.service") || strings.Contains(got, "fact cache") {
		t.Errorf("live: %q, %v", got, err)
	}

	// A fresh cache entry holding the key means no connection at all; an
	// inventory variable of the same name does not count.
	marker := filepath.Join(t.TempDir(), "connected")
	fakeBin(t, map[string]string{
		"ansible-inventory": `if [ "$ANSIBLE_CACHE_PLUGIN" = memory ]; then echo '{"ansible_host":"x"}'
else echo '{"ansible_host":"x","packages":{"vim":[{"version":"9"}]}}'; fi`,
		"ansible-playbook": `touch ` + marker,
	})
	got, err = FetchHostExtraFacts(packagesKind, "h1", nil, false)
	if err != nil || !strings.Contains(got, "vim") || !strings.Contains(got, "from fact cache") {
		t.Errorf("cache: %q, %v", got, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("cache hit still ran ansible-playbook")
	}

	got, err = FetchHostExtraFacts(servicesKind, "h1", nil, true)
	if err != nil || !strings.Contains(got, "Host unavailable") {
		t.Errorf("skip: %q, %v", got, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("skipLive ran ansible-playbook")
	}
}

func TestFetchHostExtraFacts_FailedIsContent(t *testing.T) {
	t.Cleanup(CleanupExtraStubs)
	fakeBin(t, map[string]string{"ansible-inventory": `exit 1`,
		"ansible-playbook": `echo '{"_event":"v2_runner_on_failed","hosts":{"h1":{"failed":true,"msg":"no package manager"}}}'`})
	got, err := FetchHostExtraFacts(packagesKind, "h1", nil, false)
	if err != nil || !strings.Contains(got, "Failed") || !strings.Contains(got, "no package manager") {
		t.Errorf("got %q, %v", got, err)
	}
}

// service_facts skips itself where there is no service manager (a container,
// so any execution environment): the tab says why, it is not an error whose
// text is whatever ansible printed to stderr. The event is the one a real
// EE produced.
func TestFetchHostExtraFacts_SkippedShowsTheModulesReason(t *testing.T) {
	t.Cleanup(CleanupExtraStubs)
	fakeBin(t, map[string]string{"ansible-inventory": `exit 1`, "ansible-playbook": `echo "[WARNING]: Host 'h1' is using the discovered Python interpreter" >&2
echo '{"_event":"v2_runner_on_skipped","hosts":{"h1":{"action":"ansible.builtin.service_facts","changed":false,"msg":"Failed to find any services. This can be due to privileges or some other configuration issue.","skipped":true}}}'`})
	got, err := FetchHostExtraFacts(servicesKind, "h1", nil, false)
	if err != nil {
		t.Fatalf("a skipped result is content, not an error: %v", err)
	}
	for _, want := range []string{"Skipped", "Failed to find any services"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "WARNING") || strings.Contains(got, "Error") {
		t.Errorf("stderr noise in the tab: %q", got)
	}
}

// A skipped result with no message of its own still says it was skipped.
func TestFetchHostExtraFacts_SkippedWithoutAMessage(t *testing.T) {
	t.Cleanup(CleanupExtraStubs)
	fakeBin(t, map[string]string{"ansible-inventory": `exit 1`, "ansible-playbook": `echo '{"_event":"v2_runner_on_skipped","hosts":{"h1":{"skipped":true}}}'`})
	got, err := FetchHostExtraFacts(packagesKind, "h1", nil, false)
	if err != nil || !strings.Contains(got, "Skipped") || !strings.Contains(got, "skipped on this host") {
		t.Errorf("got %q, %v", got, err)
	}
	// and with skip_reason instead of msg
	fakeBin(t, map[string]string{"ansible-inventory": `exit 1`, "ansible-playbook": `echo '{"_event":"v2_runner_on_skipped","hosts":{"h1":{"skipped":true,"skip_reason":"Conditional result was False"}}}'`})
	got, _ = FetchHostExtraFacts(packagesKind, "h1", nil, false)
	if !strings.Contains(got, "Conditional result was False") {
		t.Errorf("skip_reason not shown: %q", got)
	}
}

// A result that is not a skip still wins over an earlier skipped event, and a
// run with no result at all is still an error.
func TestFetchHostExtraFacts_OkAfterASkipIsStillOk_NothingAtAllIsStillAnError(t *testing.T) {
	t.Cleanup(CleanupExtraStubs)
	fakeBin(t, map[string]string{"ansible-inventory": `exit 1`, "ansible-playbook": `echo '{"_event":"v2_runner_on_skipped","hosts":{"h1":{"skipped":true}}}'
echo '{"_event":"v2_runner_on_ok","hosts":{"h1":{"ansible_facts":{"packages":{"vim":[{"version":"9"}]}}}}}'`})
	got, err := FetchHostExtraFacts(packagesKind, "h1", nil, false)
	if err != nil || !strings.Contains(got, "vim") || strings.Contains(got, "Skipped") {
		t.Errorf("ok after skip: %q, %v", got, err)
	}
	fakeBin(t, map[string]string{"ansible-inventory": `exit 1`, "ansible-playbook": `echo "boom" >&2`})
	if _, err := FetchHostExtraFacts(packagesKind, "h1", nil, false); err == nil {
		t.Error("no result at all must stay an error")
	}
}
