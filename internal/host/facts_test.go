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
	"encoding/json"
	"strings"
	"testing"
)

func TestRenderHostFacts(t *testing.T) {
	facts := map[string]interface{}{
		"ansible_memtotal_mb":  float64(1934),
		"ansible_big":          float64(1934000000000),
		"ansible_distribution": "Debian",
		"ansible_interfaces":   []interface{}{"lo", "eth0"},
		"ansible_default_ipv4": map[string]interface{}{"address": "10.0.0.1", "mtu": float64(1500)},
	}
	got := RenderHostFacts("", "", facts)
	for _, want := range []string{"big", " 1934000000000[-]", "memtotal_mb", " 1934[-]", "ansible_facts['<name>']", "- [", "lo[-]", "address", "10.0.0.1"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "{") || strings.Contains(got, "e+") {
		t.Errorf("flow style or exponent leaked into:\n%s", got)
	}
	if strings.Contains(got, "ansible_distribution") || strings.Contains(got, "ansible_big") {
		t.Errorf("the ansible_ prefix should be gone:\n%s", got)
	}
	if strings.Index(got, "big") > strings.Index(got, "distribution") {
		t.Errorf("keys are not alphabetical:\n%s", got)
	}
}

func TestShortFactNames(t *testing.T) {
	got := shortFactNames(map[string]interface{}{
		"ansible_architecture": "x86_64",
		"gather_subset":        []interface{}{"all"},
		"mount_points":         map[string]interface{}{},
		"ansible_local":        map[string]interface{}{},
		"local":                "taken", // collides with ansible_local
		"ansible_":             "odd",   // nothing left after the prefix
	})
	want := map[string]bool{"architecture": true, "gather_subset": true, "mount_points": true, "local": true, "ansible_local": true, "ansible_": true}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k := range want {
		if _, ok := got[k]; !ok {
			t.Errorf("missing %q in %v", k, got)
		}
	}
	if got["local"] != "taken" {
		t.Errorf("the unprefixed fact must keep its name, got %v", got["local"])
	}
}

func TestRenderHostFactsNone(t *testing.T) {
	if got := RenderHostFacts("", "", nil); !strings.Contains(got, "No facts") {
		t.Errorf("got %q", got)
	}
	if got := RenderHostFacts("", "[red]Unreachable[-]\n", nil); !strings.Contains(got, "Unreachable") {
		t.Errorf("got %q", got)
	}
}

func TestMergeExtraMounts(t *testing.T) {
	facts := map[string]interface{}{"ansible_mounts": []interface{}{
		map[string]interface{}{"mount": "/", "size_total": 10.0},
	}}
	mergeExtraMounts(facts, mountPointsOf(json.RawMessage(`{"ansible_facts":{"mount_points":{
		"/tank":{"mount":"/tank","fstype":"zfs","size_total":20},
		"/":{"mount":"/","fstype":"zfs","size_total":99},
		"/srv":{"mount":"/srv","fstype":"nfs4","size_total":30}}}}`)))
	got := FormatMounts(facts["ansible_mounts"])
	if len(got) != 3 || !strings.HasPrefix(got[0], "/ ") || !strings.HasPrefix(got[1], "/srv ") || !strings.HasPrefix(got[2], "/tank ") {
		t.Fatalf("unexpected mounts: %q", got)
	}

	// A failed mount_facts result adds nothing, and leaves a missing
	// ansible_mounts alone.
	empty := map[string]interface{}{}
	mergeExtraMounts(empty, mountPointsOf(json.RawMessage(`{"failed":true,"msg":"boom"}`)))
	if _, ok := empty["ansible_mounts"]; ok {
		t.Fatalf("failed result must not create ansible_mounts")
	}
}
