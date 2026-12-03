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
	"fmt"
	"strings"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// FactString/factStringList pull a string/[]string field out of a decoded
// ansible_facts map, tolerating an absent or wrongly-shaped key the same
// way DecodeHostResult tolerates a malformed payload elsewhere - "" / nil
// rather than a panic or an error, since a field simply not being
// gathered on a given platform is normal, not exceptional. key is the
// short fact name (e.g. "fqdn", "distribution") - both functions add the
// "ansible_" prefix themselves. Confirmed empirically (a real gather_facts
// run, not assumed from the `debug: var: ansible_facts` shape used
// elsewhere in this project, which is templated/prefix-stripped and
// looks different): the *task result JSON* this whole file reads
// (`v2_runner_on_ok`'s own `hosts.<host>.ansible_facts`) nests every
// fact under its full "ansible_<name>" key, not the short name - e.g.
// "ansible_fqdn", "ansible_processor", not "fqdn"/"processor".
func FactString(facts map[string]interface{}, key string) string {
	if v, ok := facts["ansible_"+key].(string); ok {
		return v
	}
	return ""
}

func FactStringList(facts map[string]interface{}, key string) []string {
	raw, ok := facts["ansible_"+key].([]interface{})
	if !ok {
		return nil
	}
	var out []string
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// JoinNonEmpty joins only parts that are actually non-empty - used for
// "OS"/"Distribution" summary fields, each built from two separate facts
// that could individually be missing (e.g. ansible_kernel absent on a
// platform that doesn't report one).
func JoinNonEmpty(sep string, parts ...string) string {
	var nonEmpty []string
	for _, p := range parts {
		if p != "" {
			nonEmpty = append(nonEmpty, p)
		}
	}
	return strings.Join(nonEmpty, sep)
}

// DedupProcessorModels extracts unique processor model-name strings out
// of ansible_facts' own "processor" field. Confirmed empirically (see
// host_test.go): that fact is a flat list repeating, once per logical
// core, a 3-element group of [core index, vendor id, model name] - e.g.
// ["0", "AuthenticAMD", "AMD Ryzen 5 3600 6-Core Processor", "1",
// "AuthenticAMD", "AMD Ryzen 5 3600 6-Core Processor", ...]. Rather than
// depend on that exact grouping (which could differ across platforms/
// ansible-core versions), this uses a simpler, platform-independent
// heuristic: a real model-name string always contains a space (e.g. "AMD
// Ryzen 5 3600 6-Core Processor"), while a core index ("0") or vendor id
// ("AuthenticAMD") never does - so filtering for entries containing a
// space and deduplicating, preserving first-seen order, reliably yields
// just the distinct model names (handling the rare heterogeneous-CPU case
// too) without needing to know the grouping width at all.
func DedupProcessorModels(raw interface{}) []string {
	list, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	var models []string
	for _, v := range list {
		s, ok := v.(string)
		if !ok || !strings.Contains(s, " ") {
			continue
		}
		if !seen[s] {
			seen[s] = true
			models = append(models, s)
		}
	}
	return models
}

// FormatRAM renders ansible_facts' own "memtotal_mb" (always a JSON
// number, so always a float64 once decoded into interface{}) as
// "N.N GB", one decimal place.
func FormatRAM(raw interface{}) string {
	mb, ok := raw.(float64)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%.1f GB", mb/1024)
}

// formatProcessor renders the deduplicated model names followed by
// ansible_processor_nproc in brackets, e.g. "AMD Ryzen 5 3600 (12 vCPUs)".
// nproc (the CPUs actually available to the process) is used rather than
// processor_vcpus, which reports the host's CPUs inside an LXC container.
func formatProcessor(facts map[string]interface{}) string {
	p := strings.Join(DedupProcessorModels(facts["ansible_processor"]), ", ")
	n, ok := facts["ansible_processor_nproc"].(float64)
	if !ok || n < 1 {
		return p
	}
	unit := "vCPUs"
	if n == 1 {
		unit = "vCPU"
	}
	return JoinNonEmpty(" ", p, fmt.Sprintf("(%d %s)", int(n), unit))
}

// formatDistribution renders "Debian, 13.7 (trixie)": name, version, and
// the release codename in brackets when there is one.
func formatDistribution(facts map[string]interface{}) string {
	d := JoinNonEmpty(", ", FactString(facts, "distribution"), FactString(facts, "distribution_version"))
	if rel := FactString(facts, "distribution_release"); rel != "" {
		d = JoinNonEmpty(" ", d, "("+rel+")")
	}
	return d
}

// FormatMounts renders ansible_facts' "mounts" (a list of objects with
// mount, size_total and size_available in bytes) as one "<mount>  <total>
// (<free> available)" line per mount point, in the order Ansible reports them, with
// the mount paths padded and both sizes right-aligned across all lines.
func FormatMounts(raw interface{}) []string {
	list, _ := raw.([]interface{})
	type row struct{ path, free, total string }
	var rows []row
	pathW, freeW, totalW := 0, 0, 0
	for _, e := range list {
		m, ok := e.(map[string]interface{})
		if !ok {
			continue
		}
		path, _ := m["mount"].(string)
		if path == "" {
			continue
		}
		total, _ := m["size_total"].(float64)
		avail, _ := m["size_available"].(float64)
		r := row{path, formatBytes(avail), formatBytes(total)}
		rows = append(rows, r)
		pathW = max(pathW, len(r.path))
		freeW = max(freeW, len(r.free))
		totalW = max(totalW, len(r.total))
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%-*s  %*s (%*s available)", pathW, r.path, totalW, r.total, freeW, r.free))
	}
	return out
}

func formatBytes(n float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f B", n)
	}
	return fmt.Sprintf("%.1f %s", n, units[i])
}

// VirtualizationContainerTechs/virtualizationVMTechs categorize
// ansible_facts' own "virtualization_type" (and, as a fallback,
// "virtualization_tech_guest" entries) into design-docs/HostVerb.md's own
// VM/Container/Bare Metal buckets - a documented heuristic, not an
// exhaustive list of every virtualization technology Ansible can report,
// same "good enough, not chased further" style as this project's other
// text-classification heuristics (e.g. TaskLabel's truncation,
// PrimaryOutputField's stdout-vs-msg choice). An unrecognized-but-real
// type falls back to showing the raw value rather than a wrong bucket.
var VirtualizationContainerTechs = map[string]bool{
	"docker": true, "lxc": true, "lxd": true, "podman": true,
	"container": true, "openvz": true, "jail": true, "chroot": true, "zone": true,
}
var VirtualizationVMTechs = map[string]bool{
	"kvm": true, "qemu": true, "vmware": true, "virtualbox": true,
	"xen": true, "hyperv": true, "parallels": true, "bhyve": true, "uml": true,
}

func ClassifyVirtualization(facts map[string]interface{}) string {
	role := FactString(facts, "virtualization_role")
	if role != "guest" {
		return "Bare Metal"
	}
	vtype := strings.ToLower(FactString(facts, "virtualization_type"))
	if VirtualizationContainerTechs[vtype] {
		return "Container"
	}
	if VirtualizationVMTechs[vtype] {
		return "VM"
	}
	for _, tech := range FactStringList(facts, "virtualization_tech_guest") {
		tech = strings.ToLower(tech)
		if VirtualizationContainerTechs[tech] {
			return "Container"
		}
		if VirtualizationVMTechs[tech] {
			return "VM"
		}
	}
	if vtype != "" {
		return vtype
	}
	return "Guest (unknown type)"
}

// FilterLinkLocal drops fe80::/10 link-local IPv6 addresses - present on
// essentially every interface and not generally useful for identifying a
// host, so they'd otherwise clutter the IPv6 summary line on any
// multi-interface host.
func FilterLinkLocal(addrs []string) []string {
	var out []string
	for _, a := range addrs {
		if strings.HasPrefix(a, "fe80:") {
			continue
		}
		out = append(out, a)
	}
	return out
}

// HostKeyLine is one rendered "Host key (<type>):" line - label already
// includes its own trailing colon, so formatHostSummary's own padding
// logic can treat it exactly like every other field label.
type HostKeyLine struct {
	label string
	value string
}

// HostKeyTypeOrder is modern-to-legacy, matching design-docs/HostVerb.md's
// own "show all key types present" decision - every type the host
// actually has is shown, in this fixed order, rather than picking one.
var HostKeyTypeOrder = []string{"ed25519", "ecdsa", "rsa", "dsa"}

// HostKeyLines builds one line per SSH host key type ansible_facts
// actually gathered for this host - `ansible_ssh_host_key_<type>_public`
// holds the raw base64 key material, `..._public_keytype` the matching
// wire-format prefix (e.g. "ssh-ed25519") - confirmed empirically that
// these are two separate facts, not one combined line the way `ssh-keyscan`
// or an authorized_keys file would show it.
func HostKeyLines(facts map[string]interface{}) []HostKeyLine {
	var lines []HostKeyLine
	for _, kt := range HostKeyTypeOrder {
		pub := FactString(facts, "ssh_host_key_"+kt+"_public")
		if pub == "" {
			continue
		}
		prefix := FactString(facts, "ssh_host_key_"+kt+"_public_keytype")
		if prefix == "" {
			prefix = "ssh-" + kt
		}
		lines = append(lines, HostKeyLine{
			label: fmt.Sprintf("Host key (%s):", kt),
			value: prefix + " " + pub,
		})
	}
	return lines
}

// formatCharacteristics renders the Summary page's own fixed field list
// (design-docs/HostVerb.md's "Content summary page" draft, since restyled
// into the "Characteristics" section of the restructured page - see
// formatHostSummary), label-padded to line up.
func formatCharacteristics(hostname string, facts map[string]interface{}) string {
	type field struct{ label, value string }
	fields := []field{
		{"Host", hostname},
		{"FQDN", FactString(facts, "fqdn")},
		{"OS", JoinNonEmpty(", ", FactString(facts, "system"), FactString(facts, "kernel"))},
		{"Distribution", formatDistribution(facts)},
		{"Python", FactString(facts, "python_version")},
		{"Architecture", FactString(facts, "architecture")},
		{"Processor", formatProcessor(facts)},
		{"Virtualization", ClassifyVirtualization(facts)},
		{"RAM", FormatRAM(facts["ansible_memtotal_mb"])},
		{"Mounts", ""},
		{"IPv4", strings.Join(FactStringList(facts, "all_ipv4_addresses"), ", ")},
		{"IPv6", strings.Join(FilterLinkLocal(FactStringList(facts, "all_ipv6_addresses")), ", ")},
	}
	// "Mounts" expands in place into one line per mount point; later lines
	// carry no label so the values line up under the first.
	for i, f := range fields {
		if f.label != "Mounts" {
			continue
		}
		var mounts []field
		for j, m := range FormatMounts(facts["ansible_mounts"]) {
			label := ""
			if j == 0 {
				label = "Mounts"
			}
			mounts = append(mounts, field{label, m})
		}
		if len(mounts) == 0 {
			mounts = []field{{"Mounts", ""}}
		}
		fields = append(fields[:i], append(mounts, fields[i+1:]...)...)
		break
	}

	width := 0
	for _, f := range fields {
		if l := len(f.label) + 1; l > width { // +1 for the trailing colon
			width = l
		}
	}

	var b strings.Builder
	for _, f := range fields {
		value := f.value
		if value == "" {
			value = "-"
		}
		label := f.label + ":"
		if f.label == "" {
			label = ""
		}
		fmt.Fprintf(&b, "[%s]%s[-]%s[%s]%s[-]\n", uikit.KeyHighlightColor, label, strings.Repeat(" ", width-len(label)+1), uikit.ValueHighlightColor, tview.Escape(value))
	}
	return b.String()
}

// formatHostKeyLines renders hostKeyLines' own output, label-padded to
// line up - separately from formatCharacteristics' own padding width,
// since "Host key (ed25519):" is a different width than "IPv6:" and
// pooling the two into one shared width would either under- or over-pad
// one of the two blocks for no reason.
func formatHostKeyLines(keyLines []HostKeyLine) string {
	width := 0
	for _, k := range keyLines {
		if l := len(k.label); l > width {
			width = l
		}
	}
	var b strings.Builder
	for _, k := range keyLines {
		fmt.Fprintf(&b, "[%s]%s[-]%s[%s]%s[-]\n", uikit.KeyHighlightColor, k.label, strings.Repeat(" ", width-len(k.label)+1), uikit.ValueHighlightColor, tview.Escape(k.value))
	}
	return b.String()
}
