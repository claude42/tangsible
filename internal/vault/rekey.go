package vault

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"golang.org/x/term"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/varscrawl"
	"code.aw.net/claude/tangsible/internal/vaultfile"
)

// "tangsible vault --rekey" (design-docs/Rekey.md): encrypt the vaulted values
// and the whole-file vaults of one file, or of every file the Variables
// crawl knows (-a), again with a new password. Plain output, no TUI.

// RekeyArgs is what --rekey takes: the vault options (the old password and
// its vault id) plus its own.
type RekeyArgs struct {
	Args                   // Filename is not used: see File
	File            string // the one file; empty with All
	All             bool   // -a: every file the crawl knows
	DryRun          bool   // -n: write nothing
	Yes             bool   // --yes: no confirmation
	NewPasswordFile string // --new-password-file, else the new password is asked for
	Rest            []string
}

// ParseRekeyArgs reads the arguments of "vault --rekey" (a --rekey among
// them is dropped). Rest is what no option took (-i inventory, ... for -a's
// crawl).
func ParseRekeyArgs(args []string) (RekeyArgs, error) {
	var out RekeyArgs
	var others []string
	askNew := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--rekey":
		case a == "-a" || a == "--all":
			out.All = true
		case a == "-n" || a == "--dry-run":
			out.DryRun = true
		case a == "-y" || a == "--yes":
			out.Yes = true
		case a == "--ask-new-password":
			askNew = true
		case a == "--new-password-file":
			if i+1 >= len(args) {
				return RekeyArgs{}, errors.New("--new-password-file needs a value")
			}
			out.NewPasswordFile = args[i+1]
			i++
		case strings.HasPrefix(a, "--new-password-file="):
			out.NewPasswordFile = strings.TrimPrefix(a, "--new-password-file=")
		default:
			others = append(others, a)
		}
	}
	v, rest, err := parseVaultFlags(others)
	if err != nil {
		return RekeyArgs{}, err
	}
	out.Args = v
	switch {
	case v.EncryptID != "":
		return RekeyArgs{}, errors.New("--encrypt-vault-id does not apply to --rekey: a value keeps its vault id")
	case len(v.VaultIDs) > 1:
		return RekeyArgs{}, errors.New("--rekey takes one --vault-id: only one vault id is rekeyed at a time")
	case len(v.VaultIDs) == 1 && (v.PasswordFile != "" || v.AskPass):
		return RekeyArgs{}, errors.New("the old password is given once: --vault-id, or --vault-password-file, or --ask-vault-pass")
	case askNew && out.NewPasswordFile != "":
		return RekeyArgs{}, errors.New("--new-password-file and --ask-new-password can't be used together")
	}
	file, others2, ok := config.SplitPlaybookArgsAmongOptions(rest)
	switch {
	case out.All && ok:
		return RekeyArgs{}, errors.New("give either a file or -a, not both")
	case !out.All && !ok:
		return RekeyArgs{}, errors.New("a file or -a is required (-a: every file the Variables tab knows)")
	}
	if ok {
		out.File = file
	}
	out.Rest = others2
	if out.All {
		out.Rest = rest
	}
	return out, nil
}

// oldPasswordSpec is where the old password comes from: the one --vault-id,
// else the "one password" options in ansible's order, as the vault id
// "default". The configured identity list is not used: one id is rekeyed.
func oldPasswordSpec(a Args, src passwordSources) secretSpec {
	if len(a.VaultIDs) == 1 {
		return parseVaultID(a.VaultIDs[0])
	}
	src.IdentityList = nil
	return secretSpecs(a, src)[0]
}

const rekeyUsage = "usage: tangsible vault --rekey [--here] [-a | filename] [--vault-id id@source | --vault-password-file path | --ask-vault-pass] [--new-password-file path | --ask-new-password] [-n] [--yes]"

// RunRekey is RunVaultVerb for --rekey.
func RunRekey(args []string) int {
	a, err := ParseRekeyArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, rekeyUsage)
		fmt.Fprintln(os.Stderr, "tangsible:", err)
		return 2
	}
	interactive := term.IsTerminal(int(os.Stdin.Fd()))
	return runRekey(a, os.Stdout, os.Stderr, os.Stdin, interactive, readPasswordSources(), crawlFiles)
}

// crawlFunc lists the files -a covers (see crawlFiles).
type crawlFunc func(rest []string, id string, passwords ...string) (files, notes []string, err error)

func runRekey(a RekeyArgs, out, errw io.Writer, in io.Reader, interactive bool, src passwordSources, crawl crawlFunc) int {
	spec := oldPasswordSpec(a.Args, src)
	oldPassword, err := rekeyPassword(spec.ID, spec.Source, "Old vault password", false, errw)
	if err != nil {
		fmt.Fprintln(errw, "tangsible:", err)
		return 1
	}
	var newPassword string
	if a.NewPasswordFile != "" {
		newPassword, err = readPasswordSource(spec.ID, a.NewPasswordFile)
	} else {
		newPassword, err = rekeyPassword(spec.ID, promptSource, "New vault password", true, errw)
	}
	switch {
	case err != nil:
		fmt.Fprintln(errw, "tangsible:", err)
		return 1
	case newPassword == "":
		fmt.Fprintln(errw, "tangsible: the new vault password is empty")
		return 1
	case newPassword == oldPassword:
		fmt.Fprintln(errw, "tangsible: the new password is the old one")
		return 1
	}

	files := []string{a.File}
	if a.All {
		var notes []string
		files, notes, err = crawl(a.Rest, spec.ID, oldPassword, newPassword)
		for _, n := range notes {
			fmt.Fprintln(errw, "tangsible: note:", n)
		}
		if err != nil {
			fmt.Fprintln(errw, "tangsible:", err)
			return 1
		}
		if len(files) == 0 {
			fmt.Fprintln(errw, "tangsible: the variables crawl found no files")
			return 1
		}
	}

	plans := planRekey(files, spec.ID, oldPassword, newPassword)
	if !a.All && len(plans) == 1 && plans[0].err != nil {
		fmt.Fprintf(errw, "tangsible: %s: %v\n", plans[0].path, plans[0].err)
		return 1
	}
	failed := writeRekeySummary(out, plans, spec.ID, a.DryRun)
	todo := 0
	for _, p := range plans {
		if p.changed() {
			todo++
		}
	}
	code := 0
	if failed {
		code = 1
	}
	if a.DryRun || todo == 0 {
		return code
	}

	if !a.Yes {
		if !interactive {
			fmt.Fprintln(errw, "tangsible: no terminal to confirm on: use --yes to rewrite the files")
			return 2
		}
		fmt.Fprintf(out, "\nRewrite %d file(s)? [y/N] ", todo)
		line, _ := bufio.NewReader(in).ReadString('\n')
		if l := strings.ToLower(strings.TrimSpace(line)); l != "y" && l != "yes" {
			fmt.Fprintln(out, "Nothing written.")
			return 1
		}
	}
	for _, p := range plans {
		if !p.changed() {
			continue
		}
		if err := writeAtomically(p.path, p.res.Out); err != nil {
			fmt.Fprintf(errw, "tangsible: %s: %v (files already written stay rekeyed; run it again after fixing this)\n", p.path, err)
			return 1
		}
	}
	fmt.Fprintf(out, "\nRewrote %d file(s).\n", todo)
	if failed {
		fmt.Fprintln(out, "Not everything was rekeyed: the old password can't be retired yet.")
	}
	where := "the prompt"
	if spec.Source != promptSource && spec.Source != askSource {
		where = spec.Source
	}
	fmt.Fprintf(out, "The new password is not stored anywhere: change whatever supplies the vault password (the old one came from %s) before the next run.\n", where)
	return code
}

// rekeyPassword reads a password from a file or script (source), or asks for
// it - twice when confirm is set. label is the prompt's own wording.
func rekeyPassword(id, source, label string, confirm bool, errw io.Writer) (string, error) {
	if source != promptSource && source != askSource {
		return readPasswordSource(id, source)
	}
	ask := func(what string) (string, error) {
		fmt.Fprintf(errw, "%s (%s): ", what, id)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(errw)
		if err != nil {
			return "", fmt.Errorf("couldn't read the password (it needs a terminal; --vault-password-file, --new-password-file): %w", err)
		}
		return string(b), nil
	}
	p, err := ask(label)
	if err != nil || !confirm {
		return p, err
	}
	again, err := ask("Confirm " + strings.ToLower(label[:1]) + label[1:])
	if err != nil {
		return "", err
	}
	if again != p {
		return "", errors.New("the two new passwords differ")
	}
	return p, nil
}

// filePlan is what rekeying one file would do.
type filePlan struct {
	path string
	res  vaultfile.RekeyResult
	err  error // the file could not be read or is not understood
}

func (p filePlan) changed() bool { return p.err == nil && p.res.Count(vaultfile.Rekeyed) > 0 }

// planRekey reads each file and works out its new content, writing nothing.
func planRekey(files []string, id, oldPassword, newPassword string) []filePlan {
	plans := make([]filePlan, 0, len(files))
	for _, f := range files {
		p := filePlan{path: f}
		data, err := os.ReadFile(f)
		if err != nil {
			p.err = err
		} else {
			p.res, p.err = vaultfile.Rekey(data, id, oldPassword, newPassword)
		}
		plans = append(plans, p)
	}
	return plans
}

// writeRekeySummary prints what was found: per file what is rekeyed, then
// what is left and why. failed is true when something that should have been
// rekeyed is not (a file that could not be read or understood, a value of
// this vault id the old password does not open).
func writeRekeySummary(w io.Writer, plans []filePlan, id string, dry bool) (failed bool) {
	verb := "rekeyed"
	if dry {
		fmt.Fprintf(w, "Dry run, nothing is written. Vault id %q:\n", id)
		verb = "would be rekeyed"
	} else {
		fmt.Fprintf(w, "Vault id %q:\n", id)
	}
	total, files := 0, 0
	var left []string
	for _, p := range plans {
		if p.err != nil {
			left = append(left, fmt.Sprintf("  %s: %v", display(p.path), p.err))
			failed = true
			continue
		}
		r := p.res
		var parts []string
		if n := r.Count(vaultfile.Rekeyed); n > 0 {
			files++
			total += n
			if len(r.Items) == 1 && r.Items[0].Name == vaultfile.WholeFileName {
				parts = append(parts, "whole file "+verb)
			} else {
				parts = append(parts, fmt.Sprintf("%d value(s) %s", n, verb))
			}
		}
		if n := r.Count(vaultfile.AlreadyNew); n > 0 {
			parts = append(parts, fmt.Sprintf("%d already on the new password", n))
		}
		other := map[string]bool{}
		for _, it := range r.Items {
			switch it.Status {
			case vaultfile.OtherID:
				other[idName(it.Label)] = true
			case vaultfile.NotOpened:
				left = append(left, fmt.Sprintf("  %s: %s (line %d): the old password does not open it", display(p.path), it.Name, it.Line))
				failed = true
			case vaultfile.Unsupported:
				left = append(left, fmt.Sprintf("  %s: %s (line %d): %s", display(p.path), it.Name, it.Line, it.Detail))
				failed = true
			}
		}
		if len(other) > 0 {
			ids := make([]string, 0, len(other))
			for k := range other {
				ids = append(ids, k)
			}
			sort.Strings(ids)
			parts = append(parts, fmt.Sprintf("%d left alone (other vault id: %s)", r.Count(vaultfile.OtherID), strings.Join(ids, ", ")))
		}
		if len(parts) > 0 {
			fmt.Fprintf(w, "  %s: %s\n", display(p.path), strings.Join(parts, "; "))
		}
	}
	if total == 0 {
		fmt.Fprintln(w, "  nothing to rekey")
	}
	if len(left) > 0 {
		fmt.Fprintln(w, "Left unchanged:")
		for _, l := range left {
			fmt.Fprintln(w, l)
		}
	}
	if total > 0 {
		fmt.Fprintf(w, "%d vaulted value(s) or whole file(s) in %d file(s) %s.\n", total, files, verb)
	}
	return failed
}

// idName is a vault id as shown: no label is the id "default".
func idName(label string) string {
	if label == "" {
		return "default (unlabeled)"
	}
	return label
}

// display is path relative to the working directory when that is shorter.
func display(path string) string {
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return path
}

// writeAtomically replaces the file path names (or the file a symlink there
// points to) with data: a temp file next to it, same permissions, renamed.
func writeAtomically(path string, data []byte) error {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(real)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(real), "."+filepath.Base(real)+".rekey-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), real)
}

// crawlFiles is -a's file list: every file any variable of any inventory
// host is defined in (varscrawl, as the Variables tab), except inventory
// files (INI is not YAML). The old password is passed on so that files
// encrypted as a whole can be read.
func crawlFiles(rest []string, id string, passwords ...string) (files, notes []string, err error) {
	playbook, _ := config.ResolvePlaybook()
	if _, err := os.Stat(playbook); err != nil {
		playbook = ""
	}
	args := append([]string{}, rest...)
	for _, password := range passwords {
		pw, err := os.CreateTemp("", "tangsible-rekey-*")
		if err != nil {
			return nil, nil, err
		}
		defer os.Remove(pw.Name())
		if err := pw.Chmod(0o600); err != nil {
			return nil, nil, err
		}
		if _, err := pw.WriteString(password + "\n"); err != nil {
			return nil, nil, err
		}
		pw.Close()
		if id == "" || id == "default" {
			args = append(args, "--vault-id", pw.Name())
		} else {
			args = append(args, "--vault-id", id+"@"+pw.Name())
		}
	}

	// A group_vars file encrypted as a whole needs the password for the
	// listing too.
	hosts, err := inventory.ListInventoryHosts(args)
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't list inventory hosts: %w", err)
	}
	if len(hosts) == 0 {
		return nil, nil, errors.New("no hosts found in the inventory")
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	seen := map[string]bool{}
	noted := map[string]bool{}
	var errs []string
	for _, h := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := varscrawl.Run(h, playbook, args)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", h, err))
				return
			}
			for _, n := range res.Notes {
				if !noted[n] {
					noted[n] = true
					notes = append(notes, n)
				}
			}
			for _, v := range res.Variables {
				for _, d := range v.Defs {
					if d.Path != "" && !strings.HasPrefix(d.Level, "inventory file") {
						seen[d.Path] = true
					}
				}
			}
		}()
	}
	wg.Wait()
	if len(errs) == len(hosts) {
		return nil, notes, fmt.Errorf("the variables crawl failed: %s", errs[0])
	}
	for _, e := range errs {
		notes = append(notes, "the crawl of "+e)
	}
	for p := range seen {
		files = append(files, p)
	}
	sort.Strings(files)
	sort.Strings(notes)
	return files, notes, nil
}
