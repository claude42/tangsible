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
