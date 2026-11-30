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
	// Plugin is the fully qualified name; Kind "module", "lookup",
	// "filter" (a filter always runs on the controller, wherever the task) or
	// "variable" (Plugin is a variable name, such as ansible_password).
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
	// Modules are what the Pip packages provide, as the names to import
	// (dnspython -> dns): when the base image's python3 can import all of
	// them, the Pip packages are not added. Same reasoning as Binaries.
	Modules []string
}

// Rules is the embedded table (design-docs/EEInit.md, "The rules table").
var Rules = []Rule{
	{Plugin: "community.general.dig", Kind: "lookup", Pip: []string{"dnspython"}, Modules: []string{"dns"}, Why: "the dig lookup needs dnspython"},
	{Plugin: "community.hashi_vault.hashi_vault", Kind: "lookup", Pip: []string{"hvac"}, Modules: []string{"hvac"}, Why: "the hashi_vault lookup needs hvac"},
	{Plugin: "ansible.posix.synchronize", Kind: "module", System: []string{"rsync"}, Binaries: []string{"rsync"}, Why: "synchronize runs rsync on the controller"},
	{Plugin: "community.general.json_query", Kind: "filter", Pip: []string{"jmespath"}, Modules: []string{"jmespath"}, Why: "the json_query filter needs jmespath"},
	{Plugin: "ansible.builtin.password_hash", Kind: "filter", Pip: []string{"passlib"}, Modules: []string{"passlib"}, Why: "the password_hash filter uses passlib (without it, Python's crypt module, gone in 3.13)"},
	{Plugin: "ansible_password", Kind: "variable", System: []string{"sshpass"}, Binaries: []string{"sshpass"}, Why: "a password for ssh is passed through sshpass (not needed when the connection is not ssh)"},
	{Plugin: "ansible_ssh_pass", Kind: "variable", System: []string{"sshpass"}, Binaries: []string{"sshpass"}, Why: "a password for ssh is passed through sshpass (not needed when the connection is not ssh)"},
	{Plugin: "ansible_ssh_password", Kind: "variable", System: []string{"sshpass"}, Binaries: []string{"sshpass"}, Why: "a password for ssh is passed through sshpass (not needed when the connection is not ssh)"},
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
	return len(r.Binaries) == 0 || anyIn(r.Binaries, missing)
}

// pipWanted is systemWanted for the Pip packages and the modules they
// provide.
func (r Rule) pipWanted(missing []string) bool {
	return len(r.Modules) == 0 || anyIn(r.Modules, missing)
}

func anyIn(wanted, have []string) bool {
	for _, w := range wanted {
		if contains(have, w) {
			return true
		}
	}
	return false
}

// RuleProbes are the arguments the rules of the plugins in use add to the
// base-image probe (ProbeScript): each binary of Rule.Binaries, and each
// module of Rule.Modules as "py:<module>", without duplicates.
func RuleProbes(plugins []Plugin) []string {
	var out []string
	add := func(a string) {
		if !contains(out, a) {
			out = append(out, a)
		}
	}
	for _, p := range plugins {
		rule, ok := ruleFor(p.Kind, p.FQCN)
		if !ok || (rule.ControllerOnly && !p.Controller) {
			continue
		}
		for _, b := range rule.Binaries {
			add(b)
		}
		for _, m := range rule.Modules {
			add("py:" + m)
		}
	}
	return out
}

// ImpliedPackages applies Rules to the plugins the playbook uses. A package
// asked for by several is listed once, with all the evidence. facts is what
// probing the base image with RuleProbes found: a rule's packages are left
// out when the image already provides what they do.
func ImpliedPackages(plugins []Plugin, facts BaseFacts) Implied {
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
			if p.Kind != "module" {
				label[k] = p.Kind + " " + p.Label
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
		if rule.pipWanted(facts.MissingModules) {
			for _, p := range rule.Pip {
				pip[p] = append(pip[p], comment)
			}
		}
		if !rule.systemWanted(facts.Missing) {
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
