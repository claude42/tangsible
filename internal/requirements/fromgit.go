package requirements

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/eeinit"
)

// GitSource entries: `--from-git` writes each collection as the repository
// that holds it, pinned to the commit of the release's tag (eeinit.ResolveGit,
// design-docs/Requirements.md, "Collections from git").

// listedPlain are the collections a requirements file lists as a bare name or
// a name and a version: the entries --from-git rewrites in place. Entries
// with a source or a type are left alone.
type listedPlain struct {
	Name, Version string
	// First and Last are the entry's lines (1-based, inclusive).
	First, Last int
}

// plainEntries finds them in the file's collections: list.
func plainEntries(data []byte) []listedPlain {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0]
	var list *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "collections" {
			list = root.Content[i+1]
		}
	}
	if list == nil || list.Kind != yaml.SequenceNode || list.Style&yaml.FlowStyle != 0 {
		return nil
	}
	var out []listedPlain
	for _, e := range list.Content {
		switch e.Kind {
		case yaml.ScalarNode:
			if collectionName.MatchString(e.Value) {
				out = append(out, listedPlain{Name: e.Value, First: e.Line, Last: e.Line})
			}
		case yaml.MappingNode:
			p := listedPlain{First: e.Line, Last: e.Line}
			plain := true
			for j := 0; j+1 < len(e.Content); j += 2 {
				k, v := e.Content[j], e.Content[j+1]
				if v.Kind != yaml.ScalarNode {
					plain = false
				}
				switch k.Value {
				case "name":
					p.Name = v.Value
				case "version":
					p.Version = v.Value
				default:
					plain = false
				}
				if v.Line > p.Last {
					p.Last = v.Line
				}
			}
			if plain && collectionName.MatchString(p.Name) {
				out = append(out, p)
			}
		}
	}
	return out
}

var inlineComment = regexp.MustCompile(`\s+#.*$`)

// convert rewrites the listed entries as git sources, each in place: its
// lines are replaced by the git entry, a comment after the name is kept, and
// everything else in the file stays as it is. It returns the new text and the
// entries it changed.
func convert(data []byte, pins map[string]eeinit.GitSource) ([]byte, []string) {
	entries := plainEntries(data)
	text := string(data)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	lines := strings.SplitAfter(text, "\n")
	var done []string
	// Bottom up, so the line numbers of the entries still to do hold.
	sort.Slice(entries, func(i, j int) bool { return entries[i].First > entries[j].First })
	for _, e := range entries {
		src, ok := pins[e.Name]
		if !ok || e.First < 1 || e.Last > len(lines) {
			continue
		}
		head := lines[e.First-1]
		dash := strings.Index(head, "-")
		if dash < 0 {
			continue
		}
		pad := head[:dash]
		comment := ""
		if m := inlineComment.FindString(strings.TrimRight(head, "\r\n")); m != "" {
			comment = m
		}
		note := "tag " + src.Tag
		if comment != "" {
			comment += "; " + note
		} else {
			comment = "  # " + e.Name + ": " + note
		}
		var b strings.Builder
		b.WriteString(pad + "- name: " + yamlScalar(src.URL) + comment + eol)
		b.WriteString(pad + "  type: git" + eol)
		b.WriteString(pad + "  version: " + src.Ref + eol)
		repl := b.String()
		if !strings.HasSuffix(lines[e.Last-1], "\n") {
			repl = strings.TrimRight(repl, "\r\n")
		}
		lines = append(lines[:e.First-1], append([]string{repl}, lines[e.Last:]...)...)
		done = append(done, e.Name)
	}
	sort.Strings(done)
	return []byte(strings.Join(lines, "")), done
}

func yamlScalar(s string) string {
	out, err := yaml.Marshal(s)
	if err != nil {
		return s
	}
	return strings.TrimRight(string(out), "\n")
}

// gitPlan is what --from-git decided.
type gitPlan struct {
	pins      map[string]eeinit.GitSource
	failed    map[string]string
	deps      []eeinit.GitDep
	core      string
	converted []string
}

// planGit looks up the collections wanted (the ones tangsible adds) and those
// the file lists in plain form.
func planGit(wanted []Entry, existing []byte) (*gitPlan, error) {
	versions, infos, err := eeinit.InstalledInfos()
	if err != nil {
		return nil, fmt.Errorf("--from-git needs the installed collections to find the repositories: %w", err)
	}
	var wants []eeinit.GitWant
	seen := map[string]bool{}
	// Entries that already are git sources stay as they are, but their
	// dependencies are listed too (the install runs with --no-deps).
	if req, err := eeinit.ParseRequirements(existing); err == nil && req != nil {
		for _, c := range req.Collections {
			if url, ref, ok := eeinit.GitSourceOf(c.Node); ok && !seen[c.Coll] {
				seen[c.Coll] = true
				wants = append(wants, eeinit.GitWant{Name: c.Coll, URL: url, Ref: ref})
			}
		}
	}
	for _, e := range wanted {
		if e.Extra == nil && collectionName.MatchString(e.Name) && !seen[e.Name] {
			seen[e.Name] = true
			wants = append(wants, eeinit.GitWant{Name: e.Name, Version: e.Version})
		}
	}
	for _, p := range plainEntries(existing) {
		if !seen[p.Name] {
			seen[p.Name] = true
			wants = append(wants, eeinit.GitWant{Name: p.Name, Version: p.Version})
		}
	}
	plan := &gitPlan{core: eeinit.HostAnsibleCore()}
	plan.pins, plan.failed, plan.deps = eeinit.ResolveGit(context.Background(), wants, versions, infos, plan.core)
	return plan, nil
}

// apply rewrites the plain entries of the file and turns the wanted entries
// into git sources (a dependency of one is wanted too). Entries git cannot
// place stay as they are.
func (p *gitPlan) apply(existing []byte, wanted []Entry) ([]byte, []Entry) {
	text, converted := convert(existing, p.pins)
	p.converted = converted
	var out []Entry
	have := map[string]bool{}
	for _, e := range wanted {
		have[e.Name] = true
		out = append(out, p.entry(e))
	}
	for _, d := range p.deps {
		if have[d.Name] {
			continue
		}
		if _, ok := p.pins[d.Name]; !ok {
			continue
		}
		have[d.Name] = true
		out = append(out, p.entry(Entry{Name: d.Name, Note: "dependency of " + d.Of}))
	}
	return text, out
}

func (p *gitPlan) entry(e Entry) Entry {
	src, ok := p.pins[e.Name]
	if !ok || e.Extra != nil || !collectionName.MatchString(e.Name) {
		return e
	}
	note := e.Name + " " + src.Version + ": tag " + src.Tag
	if src.Chosen {
		note = e.Name + " " + src.Version + ": tag " + src.Tag + ", chosen by tangsible"
	}
	if e.Note != "" {
		note += "; " + e.Note
	}
	return Entry{Name: src.URL, Note: note, Extra: []string{"type: git", "version: " + src.Ref}}
}

// report says what was done and what to check.
func (p *gitPlan) report(w io.Writer, file string) {
	if len(p.converted) > 0 {
		fmt.Fprintf(w, "Rewritten as git sources: %s.\n", strings.Join(p.converted, ", "))
	}
	var guessed, chosen []string
	for _, n := range sortedPins(p.pins) {
		if p.pins[n].Guessed {
			guessed = append(guessed, n)
		}
		if p.pins[n].Chosen {
			chosen = append(chosen, n)
		}
	}
	if len(chosen) > 0 {
		core := p.core
		if core == "" {
			core = "unknown"
		}
		fmt.Fprintf(w, "The release was chosen (the newest that admits this host's ansible-core %s) for: %s.\n", core, strings.Join(chosen, ", "))
	}
	if len(guessed) > 0 {
		fmt.Fprintf(w, "The repository is a guess (the convention for the community and ansible namespaces; its galaxy.yml names the collection) for: %s. Check it is the one you trust.\n", strings.Join(guessed, ", "))
	}
	failed := make([]string, 0, len(p.failed))
	for n := range p.failed {
		failed = append(failed, n)
	}
	sort.Strings(failed)
	for _, n := range failed {
		fmt.Fprintf(w, "%s stays a Galaxy entry: %s\n", n, p.failed[n])
	}
	if len(p.pins) > 0 {
		fmt.Fprintf(w, "Install with --no-deps (the dependencies are listed): ansible-galaxy collection install -r %s --no-deps\n", file)
	}
}

func sortedPins(m map[string]eeinit.GitSource) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
