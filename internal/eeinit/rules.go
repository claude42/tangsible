package eeinit

import (
	"sort"
	"strings"
)

// Rule says that using a plugin needs packages its collection doesn't
// declare (ansible-builder already installs each collection's own
// requirements.txt and bindep.txt, so this table only holds the gaps). Add a
// rule once it is checked against the plugin's documentation.
type Rule struct {
	// Plugin is the fully qualified name; Kind "module" or "lookup".
	Plugin, Kind string
	// Pip are Python requirements (pip syntax), System system packages
	// (bindep syntax).
	Pip, System []string
	// Why is one line, shown after the entry.
	Why string
	// ControllerOnly limits a module rule to tasks that run on the
	// controller: the module's own packages are otherwise its target's
	// business. A lookup always runs on the controller, so it is ignored
	// there, and so is it for a module whose action plugin runs on the
	// controller whatever the host (synchronize).
	ControllerOnly bool
	// Binaries are what the System packages provide. When the base image
	// already has all of them, the System packages are not added: an image
	// may carry the binary without the collection's bindep.txt ever having
	// matched its platform (ansible.posix lists rsync for redhat only).
	// ImpliedPackages is told which binaries the base image lacks.
	Binaries []string
}

// Rules is the embedded table (design-docs/EEInit.md, "The rules table").
var Rules = []Rule{
	{Plugin: "community.general.dig", Kind: "lookup", Pip: []string{"dnspython"}, Why: "the dig lookup needs dnspython"},
	{Plugin: "community.hashi_vault.hashi_vault", Kind: "lookup", Pip: []string{"hvac"}, Why: "the hashi_vault lookup needs hvac"},
	{Plugin: "ansible.posix.synchronize", Kind: "module", System: []string{"rsync"}, Binaries: []string{"rsync"}, Why: "synchronize runs rsync on the controller"},
}

// StanzaEntry is one line of a commented stanza: the package and the comment
// that follows it.
type StanzaEntry struct {
	Package, Comment string
}

// Implied are the packages the rules ask for, by kind of package.
type Implied struct {
	Pip, System []StanzaEntry
}

// systemWanted reports whether the rule's System packages are needed: unless
// the image has every binary they provide (missing is what the probe found
// absent).
func (r Rule) systemWanted(missing []string) bool {
	if len(r.Binaries) == 0 {
		return true
	}
	for _, b := range r.Binaries {
		if contains(missing, b) {
			return true
		}
	}
	return false
}

// RuleBinaries are the binaries the rules of the plugins in use want probed
// in the base image (Rule.Binaries), without duplicates.
func RuleBinaries(plugins []Plugin) []string {
	var out []string
	for _, p := range plugins {
		rule, ok := ruleFor(p.Kind, p.FQCN)
		if !ok || (rule.ControllerOnly && !p.Controller) {
			continue
		}
		for _, b := range rule.Binaries {
			if !contains(out, b) {
				out = append(out, b)
			}
		}
	}
	return out
}

// ImpliedPackages applies Rules to the plugins the playbook uses. A package
// asked for by several is listed once, with all the evidence. missing are the
// binaries of RuleBinaries that the base image lacks.
func ImpliedPackages(plugins []Plugin, missing []string) Implied {
	type key struct{ kind, fqcn string }
	locs := map[key][]string{}
	label := map[key]string{}
	for _, p := range plugins {
		k := key{p.Kind, p.FQCN}
		if rule, ok := ruleFor(k.kind, k.fqcn); !ok || (rule.ControllerOnly && !p.Controller) {
			continue
		}
		if label[k] == "" {
			label[k] = p.Label
			if p.Kind == "lookup" {
				label[k] = "lookup " + p.Label
			}
		}
		if !contains(locs[k], p.Loc) {
			locs[k] = append(locs[k], p.Loc)
		}
	}
	pip, sys := map[string][]string{}, map[string][]string{}
	for k, l := range locs {
		rule, _ := ruleFor(k.kind, k.fqcn)
		comment := label[k] + " (" + locsText(l) + "): " + rule.Why
		for _, p := range rule.Pip {
			pip[p] = append(pip[p], comment)
		}
		if !rule.systemWanted(missing) {
			continue
		}
		for _, p := range rule.System {
			sys[p] = append(sys[p], comment)
		}
	}
	return Implied{Pip: entries(pip), System: entries(sys)}
}

func ruleFor(kind, fqcn string) (Rule, bool) {
	for _, r := range Rules {
		if r.Kind == kind && r.Plugin == fqcn {
			return r, true
		}
	}
	return Rule{}, false
}

// entries turns package -> comments into sorted entries.
func entries(m map[string][]string) []StanzaEntry {
	var out []StanzaEntry
	for pkg, comments := range m {
		sort.Strings(comments)
		out = append(out, StanzaEntry{pkg, strings.Join(comments, "; ")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Package < out[j].Package })
	return out
}
