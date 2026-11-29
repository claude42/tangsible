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
	"reflect"
	"strings"
	"testing"
)

func TestDedupProcessorModels(t *testing.T) {
	// Real shape confirmed empirically: repeating [index, vendor, model] triples.
	realShape := []interface{}{
		"0", "AuthenticAMD", "AMD Ryzen 5 3600 6-Core Processor",
		"1", "AuthenticAMD", "AMD Ryzen 5 3600 6-Core Processor",
	}
	if got := DedupProcessorModels(realShape); !reflect.DeepEqual(got, []string{"AMD Ryzen 5 3600 6-Core Processor"}) {
		t.Errorf("dedupProcessorModels(realShape) = %v", got)
	}

	if got := DedupProcessorModels("not a list"); got != nil {
		t.Errorf("dedupProcessorModels(non-list) = %v, want nil", got)
	}

	if got := DedupProcessorModels([]interface{}{}); got != nil {
		t.Errorf("dedupProcessorModels(empty) = %v, want nil", got)
	}
}

func TestFormatRAM(t *testing.T) {
	if got := FormatRAM(float64(49152)); got != "48.0 GB" {
		t.Errorf("formatRAM(49152) = %q, want %q", got, "48.0 GB")
	}
	if got := FormatRAM("not a number"); got != "" {
		t.Errorf("formatRAM(non-number) = %q, want empty", got)
	}
}

func TestClassifyVirtualization(t *testing.T) {
	cases := []struct {
		name  string
		facts map[string]interface{}
		want  string
	}{
		{"bare metal (host role)", map[string]interface{}{"ansible_virtualization_role": "host"}, "Bare Metal"},
		{"bare metal (NA role)", map[string]interface{}{"ansible_virtualization_role": "NA"}, "Bare Metal"},
		{"guest lxc container", map[string]interface{}{"ansible_virtualization_role": "guest", "ansible_virtualization_type": "lxc"}, "Container"},
		{"guest kvm VM", map[string]interface{}{"ansible_virtualization_role": "guest", "ansible_virtualization_type": "kvm"}, "VM"},
		{
			"guest unknown type, tech_guest fallback to container",
			map[string]interface{}{
				"ansible_virtualization_role": "guest",
				"ansible_virtualization_type": "some-future-thing",
				"ansible_virtualization_tech_guest": []interface{}{
					"container", "docker",
				},
			},
			"Container",
		},
		{
			"guest, totally unrecognized type, no usable tech_guest",
			map[string]interface{}{"ansible_virtualization_role": "guest", "ansible_virtualization_type": "mystery-hypervisor"},
			"mystery-hypervisor",
		},
		{
			"guest, no type at all",
			map[string]interface{}{"ansible_virtualization_role": "guest"},
			"Guest (unknown type)",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ClassifyVirtualization(c.facts); got != c.want {
				t.Errorf("classifyVirtualization(%+v) = %q, want %q", c.facts, got, c.want)
			}
		})
	}
}

func TestFilterLinkLocal(t *testing.T) {
	in := []string{"2a01:4f9:3080:14ad::104", "fe80::be24:11ff:fea8:39c", "::1"}
	want := []string{"2a01:4f9:3080:14ad::104", "::1"}
	if got := FilterLinkLocal(in); !reflect.DeepEqual(got, want) {
		t.Errorf("filterLinkLocal() = %v, want %v", got, want)
	}
}

func TestHostKeyLines(t *testing.T) {
	facts := map[string]interface{}{
		"ansible_ssh_host_key_rsa_public":             "AAAARSA",
		"ansible_ssh_host_key_rsa_public_keytype":     "ssh-rsa",
		"ansible_ssh_host_key_ed25519_public":         "AAAAED",
		"ansible_ssh_host_key_ed25519_public_keytype": "ssh-ed25519",
		"ansible_ssh_host_key_ecdsa_public":           "AAAAECDSA",
		"ansible_ssh_host_key_ecdsa_public_keytype":   "ecdsa-sha2-nistp256",
	}
	got := HostKeyLines(facts)
	want := []HostKeyLine{
		{label: "Host key (ed25519):", value: "ssh-ed25519 AAAAED"},
		{label: "Host key (ecdsa):", value: "ecdsa-sha2-nistp256 AAAAECDSA"},
		{label: "Host key (rsa):", value: "ssh-rsa AAAARSA"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hostKeyLines() = %+v, want %+v", got, want)
	}

	if got := HostKeyLines(map[string]interface{}{}); len(got) != 0 {
		t.Errorf("hostKeyLines(empty) = %+v, want empty", got)
	}
}

func TestFormatHostSummary(t *testing.T) {
	facts := map[string]interface{}{
		"ansible_fqdn":                 "web1.example.com",
		"ansible_system":               "Linux",
		"ansible_kernel":               "6.1.0-13-amd64",
		"ansible_distribution":         "Debian",
		"ansible_distribution_version": "13.6",
		"ansible_distribution_release": "trixie",
		"ansible_python_version":       "3.13.5",
		"ansible_mounts": []interface{}{
			map[string]interface{}{"mount": "/", "size_total": float64(10737418240), "size_available": float64(5368709120)},
			map[string]interface{}{"mount": "/boot", "size_total": float64(536870912), "size_available": float64(268435456)},
		},
		"ansible_architecture":                        "x86_64",
		"ansible_processor":                           []interface{}{"0", "AuthenticAMD", "AMD Ryzen 5 3600 6-Core Processor"},
		"ansible_processor_nproc":                     float64(12),
		"ansible_memtotal_mb":                         float64(49152),
		"ansible_virtualization_role":                 "guest",
		"ansible_virtualization_type":                 "lxc",
		"ansible_all_ipv4_addresses":                  []interface{}{"10.0.0.104"},
		"ansible_all_ipv6_addresses":                  []interface{}{"2a01:4f9:3080:14ad::104", "fe80::abc"},
		"ansible_ssh_host_key_ed25519_public":         "AAAAED",
		"ansible_ssh_host_key_ed25519_public_keytype": "ssh-ed25519",
	}
	got := formatCharacteristics("web1", facts)

	for _, want := range []string{
		"[green]Host:[-]           [lightsteelblue]web1[-]\n",
		"[green]FQDN:[-]           [lightsteelblue]web1.example.com[-]\n",
		"[green]OS:[-]             [lightsteelblue]Linux, 6.1.0-13-amd64[-]\n",
		"[green]Distribution:[-]   [lightsteelblue]Debian, 13.6 (trixie)[-]\n",
		"[green]Python:[-]         [lightsteelblue]3.13.5[-]\n",
		"[green]Mounts:[-]         [lightsteelblue]/       10.0 GB (  5.0 GB available)[-]\n",
		"[green][-]                [lightsteelblue]/boot  512.0 MB (256.0 MB available)[-]\n",
		"[green]Architecture:[-]   [lightsteelblue]x86_64[-]\n",
		"[green]Processor:[-]      [lightsteelblue]AMD Ryzen 5 3600 6-Core Processor (12 vCPUs)[-]\n",
		"[green]RAM:[-]            [lightsteelblue]48.0 GB[-]\n",
		"[green]Virtualization:[-] [lightsteelblue]Container[-]\n",
		"[green]IPv4:[-]           [lightsteelblue]10.0.0.104[-]\n",
		"[green]IPv6:[-]           [lightsteelblue]2a01:4f9:3080:14ad::104[-]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("formatCharacteristics() missing line %q\nfull output:\n%s", want, got)
		}
	}
	if got := formatHostKeyLines(HostKeyLines(facts)); !strings.Contains(got, "[green]Host key (ed25519):[-] [lightsteelblue]ssh-ed25519 AAAAED[-]\n") {
		t.Errorf("formatHostKeyLines(HostKeyLines(facts)) = %q, missing the ed25519 line", got)
	}
	if strings.Contains(got, "fe80::abc") {
		t.Errorf("formatCharacteristics() should have filtered the link-local IPv6 address, got:\n%s", got)
	}
}
