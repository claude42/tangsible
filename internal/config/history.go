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

package config

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// TangsibleStatePath is .tangsible/state.toml - see stateConfig's own doc
// comment. Shared by this file's own read/write functions and main.go's
// three appendInvocation call sites plus the "rerun" verb's cfg read.
var TangsibleStatePath = filepath.Join(TangsibleDir, "state.toml")

// MaxHistoryPerPlaybook bounds how many past invocations are kept per
// playbook in state.toml's [[history]] table - arbitrary, per-project
// discussion (there's no principled number here, just "enough to be
// useful without growing the file forever").
const MaxHistoryPerPlaybook = 20

// InvocationRecord is one recorded invocation of a playbook or role - one
// entry in playbookHistory.Invocations. Args is unchanged from before
// design-docs/Revisit.md: the single space-joined string form of that run's
// passthrough args (see argsToHistoryString/historyStringToArgs in
// rerunargs.go), the same shape the user would have typed after the
// playbook name (or role name) on the command line, including an empty
// string for "no extra args at all" - still all `rerun`'s own pre-fill
// (lastInvocation) ever reads.
//
// Time/ExitCode/RunID exist for design-docs/Revisit.md's "revisit" verb.
// appendInvocation sets Args and Time (RFC3339, this generation's own start)
// immediately, before the generation is even spawned - "an invocation is an
// invocation," same reasoning as before this existed, independent of
// whether the run goes on to succeed, fail, or gets killed outright.
// ExitCode/RunID are only known once the generation actually finishes, so
// they start unset and are filled in later by finalizeInvocation - ExitCode
// is a pointer specifically so "not finished yet" (nil) can never be
// confused with "finished, exit code 0" (the two would be indistinguishable
// as a plain int, and revisit's own list view needs to tell them apart:
// see design-docs/Revisit.md's list-building pruning). RunID names the
// sibling .tangsible/runs/<RunID>.jsonl/.stderr files this generation's own
// raw event log and stderr were saved under (runlog.go) - empty if that
// save was never attempted, never succeeded, or (later) if revisit's own
// pruning found the files gone and cleared it back out.
type InvocationRecord struct {
	Args     string `toml:"args"`
	Time     string `toml:"time,omitempty"`
	ExitCode *int   `toml:"exit_code,omitempty"`
	RunID    string `toml:"run_id,omitempty"`
	// Name is an optional user-assigned label for this run
	// (design-docs/Revisit.md, "Name runs"), set from revisit's list.
	// Per run, not per target: a rerun starts blank.
	Name string `toml:"name,omitempty"`
	// Pinned keeps this run at the top of revisit's list and exempt from
	// the retention cap (design-docs/Revisit.md, "Pin runs"). Per run: a
	// rerun starts unpinned.
	Pinned bool `toml:"pinned,omitempty"`
	// EE is the execution environment this run used
	// (design-docs/ExecutionEnvironments.md): its image, "host" for a
	// host run made while an image was configured (so a rerun doesn't
	// quietly switch to the configured image), or "" - not recorded,
	// which is every run without an execution environment configured.
	EE string `toml:"ee,omitempty"`
}

// PlaybookHistory is one [[history]] entry in state.toml: either a
// playbook path or a role name (design-docs/Tangsible role.md) - exactly
// one of Playbook/Role is ever set on a given entry, never both - and its
// past invocations, oldest first.
type PlaybookHistory struct {
	Playbook string `toml:"playbook,omitempty"`
	Role     string `toml:"role,omitempty"`
	// Test is the role directory of "tangsible test" runs
	// (design-docs/Molecule.md), instead of Playbook/Role.
	Test        string             `toml:"test,omitempty"`
	Invocations []InvocationRecord `toml:"invocations"`
}

// StateConfig is the shape of .tangsible/state.toml - entirely app-owned:
// Tangsible reads AND writes this file, on every invocation of every verb
// (see appendInvocation), the same full-rewrite approach the old single
// .tangsible file used for everything before
// design-docs/Dottangsible-directory.md's split. Safe here specifically
// because nothing in state.toml is ever meant to be hand-edited - unlike
// the separate, user-authored settingsConfig (resolve.go), there's no
// user content a rewrite could ever clobber.
type StateConfig struct {
	General struct {
		// Last is the playbook path or role name (see "tangsible role",
		// design-docs/Tangsible role.md) of the most recent invocation of
		// *any* verb, updated by appendInvocation on every one - what
		// "tangsible rerun" (no playbook given) resolves to (Rerun.md).
		// One field for both, not two parallel ones: a playbook path and
		// a role name are never really ambiguous in practice (a playbook
		// almost always has a .yml/.yaml extension or a path separator; a
		// role name is a bare identifier), and whichever of a
		// playbookHistory entry's own Playbook/Role fields matches this
		// value at lookup time (see lastTarget) says which kind it was -
		// no separate flag needed. Distinct from History's own
		// per-playbook/per-role ordering: History preserves insertion
		// order of *which targets have ever been seen*, not *when* each
		// was last touched relative to the others, so it can't answer
		// "what ran most recently" on its own - this one field can,
		// without restructuring History itself or adding per-invocation
		// timestamps.
		Last string `toml:"last"`
	} `toml:"general"`
	History []PlaybookHistory `toml:"history"`
}

// EnsureParentDir creates path's parent directory (and any missing
// ancestors) if it doesn't already exist. In practice this only ever
// needs to create .tangsible/ itself, on state.toml's first write in a
// project - config.toml is user-authored and Tangsible never creates it
// (see settingsConfig's own doc comment), so nothing else in this program
// ever needs to create anything under .tangsible/.
//
// Handles exactly one legibility problem, deliberately not more (per
// design-docs/Dottangsible-directory.md: no migration code, just make the
// failure mode legible): a pre-upgrade project's .tangsible was a plain
// file, not a directory. If that old file is still sitting at this exact
// path when os.MkdirAll tries to create the new directory over it, the
// resulting error is a bare "mkdir .tangsible: not a directory" - not
// wrong, but gives no hint why, especially to someone hitting this cold
// after an upgrade with no memory of this design doc. Detected here
// explicitly (stat first, check !IsDir) rather than left to MkdirAll's own
// text, so the message can say the one thing MkdirAll's own error can't:
// that this is a known upgrade artifact and the fix is to delete it.
//
// 0o700, not 0o755: .tangsible/ (and its runs/ subdirectory - CreateRunLog/
// WriteRunStderr call this too, via their own jsonlPath/stderrPath) holds
// private application state, not shareable content - state.toml's own
// invocation history can carry arbitrary passthrough args (an --extra-vars
// value, say), and runs/*.jsonl holds each generation's complete raw
// Ansible result payload (module args, registered vars, command output,
// ...), neither of which ansible's own no_log necessarily scrubs before it
// ever reaches this app. A real gap a code review caught: nothing here
// stops another local user from just reading it. The explicit os.Chmod
// below self-heals a directory created by an older build before this
// existed (or under a looser umask) the same best-effort way
// PruneMissingRunLogs already self-heals a stale manifest - MkdirAll's own
// mode only ever applies to a directory it actually creates, never one
// that's already there.
func EnsureParentDir(path string) error {
	dir := filepath.Dir(path)
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return fmt.Errorf(
			"%s exists as a plain file, not a directory - this looks like a pre-upgrade .tangsible file (see design-docs/Dottangsible-directory.md); it's safe to delete (Tangsible only ever used it for local invocation history), and Tangsible will recreate %s/ on its own next time",
			dir, dir,
		)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o700)
	return nil
}

// WriteState writes cfg to path (state.toml) as TOML, overwriting whatever
// was there and creating .tangsible/ first if necessary (see
// ensureParentDir). This is a full rewrite, not an in-place edit - safe
// here, unlike the old single .tangsible file this replaces, because
// state.toml is entirely app-owned (see stateConfig's own doc comment):
// there is no user-authored content left in this file for a rewrite to
// lose.
//
// Written at 0o600 (the explicit tmp.Chmod below - os.CreateTemp's own
// default already happens to be 0o600, but not documented as an API
// guarantee to rely on silently) - state.toml can carry arbitrary
// passthrough args in its invocation history (see EnsureParentDir's own
// note on why .tangsible/ itself is private). Every write is a brand new
// file swapped in by rename (below), which is what makes this
// self-healing for free: a state.toml left world/group-readable by a
// build predating this fix gets replaced outright by a private one the
// very next time anything is recorded, with no separate chmod-in-place
// step needed.
//
// Written via a temp-file-plus-rename, not truncate-then-write-in-place -
// a real gap a code review caught: writing straight into path means a
// process kill/crash/full-disk failure partway through can leave
// state.toml truncated or half-written, and this file is what ties every
// saved run-log file (runlog.go) to the invocation history that
// references it (AppendInvocation's own doc comment goes into the
// consequence of that further). os.CreateTemp in the *same* directory as
// path (never a system temp dir, which risks landing on a different
// filesystem - os.Rename across filesystems fails outright) plus
// os.Rename is the standard way to get "either the old file or the new
// one exists, never a half-written mix" - a rename is a single directory-
// entry update, atomic on every filesystem this app cares about. tmp.Sync()
// before closing flushes the new content itself to disk ahead of that
// rename - deliberately not extended to fsync-ing the directory entry too,
// which for a tiny, frequently-rewritten, non-critical state file (a
// missed history append is, worst case, one rerun's own pre-fill data)
// would be more durability than this ever needs.
func WriteState(path string, cfg StateConfig) error {
	if err := EnsureParentDir(path); err != nil {
		return err
	}

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op once the rename below succeeds

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := toml.NewEncoder(tmp).Encode(cfg); err != nil {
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
	return os.Rename(tmpPath, path)
}

// ReadState reads path (state.toml) via readTOMLFile (resolve.go). Shared
// by appendInvocation (this file) and main.go's "rerun" verb, which reads
// it fresh once per invocation to build the cfg resolveRerun needs.
//
// A file that cannot be parsed is moved to path+".corrupt" (replacing an
// older one) and the history starts empty: the next write would otherwise
// replace the unreadable file, and the history in it, without a trace.
func ReadState(path string) StateConfig {
	if _, err := os.Stat(path); err != nil {
		return StateConfig{}
	}
	var v StateConfig
	_, dropped, err := decodeTolerant(path, &v)
	if err != nil {
		if rerr := os.Rename(path, path+".corrupt"); rerr == nil {
			addPendingWarnings([]string{fmt.Sprintf("tangsible: couldn't parse %s: %v - the file is kept as %s.corrupt and the history starts empty", path, err, path)})
		} else {
			warnParse(path, err)
		}
		return StateConfig{}
	}
	warnDropped(path, dropped)
	return v
}

// AppendInvocation records one new invocation (argsString, as produced by
// argsToHistoryString) under the matching [[history]] entry in path,
// creating that entry if it doesn't exist yet, and capping it at
// maxHistoryPerPlaybook (dropping the oldest once that's exceeded - see
// appendCapped, which also reports what got dropped so this can delete any
// saved run-log files, runlog.go, that go with it). Exactly one of
// playbook/role is expected non-empty, matching playbookHistory's own shape
// - a plain "tangsible run"/"tangsible rerun" of a playbook passes
// (playbook, "") and "tangsible role" (or a rerun that resolves to one -
// see resolveRerun) passes ("", role). Also updates General.Last to
// whichever of the two was given - every invocation of every verb funnels
// through here, which is what makes this the single place that keeps it
// current (see stateConfig's own doc comment). Reads the file fresh and
// writes the whole thing back, under withStateLock: several tangsible
// processes in one project (a parallel build) must not lose each other's
// records.
//
// The new record's own Time is stamped here (RFC3339, this generation's own
// start) rather than threaded in from the caller - every call site wants
// "now," so there's nothing a parameter would add. ExitCode/RunID start
// unset; see finalizeInvocation for when those are filled in.
//
// Deletes any evicted entries' saved run-log files only *after* WriteState
// has actually succeeded - another real gap the same review caught: doing
// it before (the original order) meant a WriteState failure left the
// still-unwritten old state.toml referencing RunIDs whose files had
// already been deleted out from under it, a dangling reference revisit
// would then have to discover and self-heal around (PruneMissingRunLogs)
// rather than never creating in the first place. The reverse ordering's
// only failure mode - WriteState succeeds but a later DeleteRunLog call
// doesn't run at all (process killed in between) - just leaves an orphan
// file on disk, never a reference to nothing; harmless, and no worse than
// DeleteRunLog's own already-documented best-effort tolerance for a
// mid-delete failure.
// TestHistoryPrefix marks a role argument of AppendInvocationEE and
// FinalizeInvocation as the target of a "tangsible test" run: the rest is
// the role's directory, kept in PlaybookHistory.Test. It lets runner's
// generation code, which knows a playbook and a role name only, record a
// test run too.
const TestHistoryPrefix = "test:"

// TestHistoryTarget is the role argument that records a test run of roleDir.
func TestHistoryTarget(roleDir string) string { return TestHistoryPrefix + roleDir }

// historyTarget resolves the (playbook, role) arguments of the history
// functions into a matcher and, for a new entry, the fields to set.
func historyTarget(playbook, role string) (match func(PlaybookHistory) bool, fresh PlaybookHistory) {
	if dir, ok := strings.CutPrefix(role, TestHistoryPrefix); ok {
		return func(h PlaybookHistory) bool { return h.Test == dir }, PlaybookHistory{Test: dir}
	}
	return func(h PlaybookHistory) bool {
			return (playbook != "" && h.Playbook == playbook) || (role != "" && h.Role == role)
		},
		PlaybookHistory{Playbook: playbook, Role: role}
}

func AppendInvocation(path, playbook, role, argsString string) error {
	return AppendInvocationEE(path, playbook, role, argsString, "")
}

// AppendInvocationEE is AppendInvocation that also records the run's
// execution environment (InvocationRecord.EE).
func AppendInvocationEE(path, playbook, role, argsString, ee string) error {
	var evicted []InvocationRecord
	err := withStateLock(path, func() (err error) {
		evicted, err = appendInvocation(path, playbook, role, argsString, ee)
		return err
	})
	if err != nil {
		return err
	}
	for _, e := range evicted {
		DeleteRunLog(path, e.RunID)
	}
	return nil
}

func appendInvocation(path, playbook, role, argsString, ee string) ([]InvocationRecord, error) {
	cfg := ReadState(path)

	next := InvocationRecord{Args: argsString, Time: time.Now().UTC().Format(time.RFC3339), EE: ee}

	match, fresh := historyTarget(playbook, role)
	found := false
	var evicted []InvocationRecord
	for i := range cfg.History {
		h := &cfg.History[i]
		if match(*h) {
			h.Invocations, evicted = AppendCapped(h.Invocations, next, MaxHistoryPerPlaybook)
			found = true
			break
		}
	}
	if !found {
		fresh.Invocations = []InvocationRecord{next}
		cfg.History = append(cfg.History, fresh)
	}
	switch {
	case fresh.Test != "":
		// General.Last is what a bare "tangsible rerun" repeats: not a test.
	case playbook != "":
		cfg.General.Last = playbook
	default:
		cfg.General.Last = role
	}

	if err := WriteState(path, cfg); err != nil {
		return nil, err
	}
	return evicted, nil
}

// FinalizeInvocation fills in the two fields appendInvocation's own call
// (always made first, right before that generation was spawned) couldn't
// know yet: the process's actual exit code, and runID - the id of the
// sibling .tangsible/runs/<runID>.{jsonl,stderr} files this generation's
// raw event log and stderr were saved under (runlog.go), or "" if that save
// was never attempted or didn't succeed. Updates the *last* invocation
// recorded for playbook/role, which is always the one this call is meant
// for: only one generation is ever in flight for a given playbook/role at a
// time, and nothing else appends to that same target's history between this
// generation's own appendInvocation call and it actually finishing.
//
// Best-effort, same tolerance appendInvocation itself has for its own
// failures: a write failure here just means this one generation's history
// entry keeps an unset exit code and isn't revisitable, never fatal to the
// run itself.
func FinalizeInvocation(path, playbook, role string, exitCode int, runID string) error {
	return withStateLock(path, func() error { return finalizeInvocation(path, playbook, role, exitCode, runID) })
}

func finalizeInvocation(path, playbook, role string, exitCode int, runID string) error {
	cfg := ReadState(path)

	match, _ := historyTarget(playbook, role)
	for i := range cfg.History {
		h := &cfg.History[i]
		if match(*h) {
			if n := len(h.Invocations); n > 0 {
				code := exitCode
				h.Invocations[n-1].ExitCode = &code
				h.Invocations[n-1].RunID = runID
			}
			break
		}
	}

	return WriteState(path, cfg)
}

// RenameInvocation sets (or, with name == "", clears) the Name of the
// invocation whose RunID is runID, wherever in the history it lives. A
// runID that matches nothing is a no-op, not an error - the entry may have
// been evicted by retention since the caller listed it.
func RenameInvocation(path, runID, name string) error {
	return updateInvocation(path, runID, func(inv *InvocationRecord) { inv.Name = name })
}

// SetInvocationPinned pins or unpins the invocation whose RunID is runID.
// Unknown runID: no-op, as in RenameInvocation.
func SetInvocationPinned(path, runID string, pinned bool) error {
	return updateInvocation(path, runID, func(inv *InvocationRecord) { inv.Pinned = pinned })
}

// updateInvocation applies change to the invocation whose RunID is runID and
// saves the state; an empty or unknown runID is a no-op.
func updateInvocation(path, runID string, change func(*InvocationRecord)) error {
	if runID == "" {
		return nil
	}
	return withStateLock(path, func() error { return updateInvocationLocked(path, runID, change) })
}

func updateInvocationLocked(path, runID string, change func(*InvocationRecord)) error {
	cfg := ReadState(path)
	for i := range cfg.History {
		for j := range cfg.History[i].Invocations {
			if inv := &cfg.History[i].Invocations[j]; inv.RunID == runID {
				change(inv)
				return WriteState(path, cfg)
			}
		}
	}
	return nil
}

// DeleteInvocation removes the whole invocation record whose RunID is
// runID - and its saved run files - from the history, unlike the pruning of
// vanished logs (PruneMissingRunLogs), which keeps the record. The target's
// own [[history]] entry stays even if this was its last invocation: every
// reader already copes with an empty Invocations, and general.last may still
// point at it. An unknown runID is a no-op.
func DeleteInvocation(path, runID string) error {
	if runID == "" {
		return nil
	}
	return withStateLock(path, func() error { return deleteInvocation(path, runID) })
}

func deleteInvocation(path, runID string) error {
	cfg := ReadState(path)
	for i := range cfg.History {
		h := &cfg.History[i]
		for j := range h.Invocations {
			if h.Invocations[j].RunID != runID {
				continue
			}
			h.Invocations = append(h.Invocations[:j], h.Invocations[j+1:]...)
			if err := WriteState(path, cfg); err != nil {
				return err
			}
			DeleteRunLog(path, runID)
			return nil
		}
	}
	return nil
}

// LastTarget resolves cfg.General.Last - the playbook path or role name of
// the most recently invoked verb, of either kind, see stateConfig's own
// doc comment - against cfg.History, returning the matching entry itself
// (which carries its own Invocations to pre-fill a rerun from) so the
// caller can tell a playbook rerun from a role rerun by checking which of
// the returned entry's own Playbook/Role fields is non-empty. What
// "tangsible rerun" with no playbook (or role) given resolves to
// (Rerun.md, design-docs/Tangsible role.md).
//
// Falls back to cfg.History's own single entry, of either kind, when Last
// is unset but there's exactly one entry on record: a real gap this
// covers, not a hypothetical - a state.toml written entirely by a build
// that predates this field (or its own predecessor, LastPlaybook) has
// [[history]] entries but no general.last at all, and the common case
// there is a single-target project, where "what ran last" isn't actually
// ambiguous even without a recorded answer - there's only one candidate.
// Two or more entries with no Last genuinely can't be disambiguated this
// way (History preserves first-seen order, not recency - see
// stateConfig's own doc comment), so that case still falls through to
// "not ok."
//
// A playbook and a role sharing the exact same literal name would make
// this ambiguous too - vanishingly unlikely (see stateConfig's own doc
// comment) and not worth more machinery than picking one deterministically
// if it ever happens: a role match wins over a playbook match.
func LastTarget(cfg StateConfig) (PlaybookHistory, bool) {
	if cfg.General.Last != "" {
		var playbookMatch, roleMatch *PlaybookHistory
		for i := range cfg.History {
			h := &cfg.History[i]
			switch {
			case h.Test != "":
				// not a target "tangsible rerun" can repeat
			case h.Role != "" && h.Role == cfg.General.Last:
				roleMatch = h
			case h.Playbook != "" && h.Playbook == cfg.General.Last:
				playbookMatch = h
			}
		}
		if roleMatch != nil {
			return *roleMatch, true
		}
		if playbookMatch != nil {
			return *playbookMatch, true
		}
	}
	if len(cfg.History) == 1 && cfg.History[0].Test == "" {
		return cfg.History[0], true
	}
	return PlaybookHistory{}, false
}

// AppendCapped appends next to existing, dropping the oldest unpinned
// entries until at most max unpinned ones remain. Pinned entries are never
// dropped and don't count toward max, so pinning doesn't shrink the room
// for new history. evicted is whatever got dropped, oldest first, so a
// caller with side effects to clean up per-entry (appendInvocation deleting
// a dropped entry's own saved run-log files) has something to iterate.
func AppendCapped(existing []InvocationRecord, next InvocationRecord, max int) (result, evicted []InvocationRecord) {
	out := append(existing, next)
	unpinned := 0
	for _, r := range out {
		if !r.Pinned {
			unpinned++
		}
	}
	if unpinned <= max {
		return out, nil
	}
	drop := unpinned - max
	kept := make([]InvocationRecord, 0, len(out))
	for _, r := range out {
		if !r.Pinned && drop > 0 {
			evicted = append(evicted, r)
			drop--
			continue
		}
		kept = append(kept, r)
	}
	return kept, evicted
}

// LastInvocation returns the most recently recorded invocation string
// (invocationRecord.Args) for playbook out of cfg, and false if there's no
// history entry for it (or that entry has no invocations recorded).
func LastInvocation(cfg StateConfig, playbook string) (string, bool) {
	for _, h := range cfg.History {
		if h.Playbook != playbook {
			continue
		}
		if len(h.Invocations) == 0 {
			return "", false
		}
		return h.Invocations[len(h.Invocations)-1].Args, true
	}
	return "", false
}

// LastInvocationRecord is LastInvocation's own sibling, returning the
// whole InvocationRecord rather than just its Args - needed by
// ResolveRerun (rerunresolve.go) for design-docs/Rerun.md's "Extend rerun
// dialog": the "rerun" verb's own Only-failed/Only-unreachable/
// Resume-where-failed defaults need that invocation's RunID to replay its
// saved run log (runner.ReplayRunLog), which Args alone can't provide.
// LastInvocation itself is left untouched - every other caller only ever
// wanted Args.
func LastInvocationRecord(cfg StateConfig, playbook string) (InvocationRecord, bool) {
	for _, h := range cfg.History {
		if h.Playbook != playbook {
			continue
		}
		if len(h.Invocations) == 0 {
			return InvocationRecord{}, false
		}
		return h.Invocations[len(h.Invocations)-1], true
	}
	return InvocationRecord{}, false
}

// PruneMissingRunLogs reads path (state.toml), clears the RunID of every
// invocationRecord whose saved .jsonl file (runlog.go's runLogPaths) no
// longer exists on disk, writes the result back if anything changed, and
// returns the resulting cfg either way - design-docs/Revisit.md's own
// answer to "what if the manifest says a run is revisitable but its data
// is actually gone" (hand-deleted, disk cleanup, ...): rather than showing
// an error when the user picks such an entry, it's simply never offered in
// the first place, self-healing on every "revisit" invocation. Only the
// .jsonl file is checked - .stderr is supplementary (not yet surfaced
// anywhere - see writeRunStderr's own doc comment), so its absence alone
// doesn't disqualify an otherwise-good entry.
//
// Deliberately clears RunID only, leaving Args/Time/ExitCode in place: that
// same Invocations list also feeds "rerun"'s own tags/hosts pre-fill
// (lastInvocation), a use that has nothing to do with whether this run's
// saved *data* still exists - clearing the whole record would quietly
// degrade that unrelated feature as a side effect.
func PruneMissingRunLogs(path string) (StateConfig, error) {
	var cfg StateConfig
	err := withStateLock(path, func() (err error) {
		cfg, err = pruneMissingRunLogs(path)
		return err
	})
	return cfg, err
}

func pruneMissingRunLogs(path string) (StateConfig, error) {
	cfg := ReadState(path)

	changed := false
	for i := range cfg.History {
		h := &cfg.History[i]
		for j := range h.Invocations {
			inv := &h.Invocations[j]
			if inv.RunID == "" {
				continue
			}
			jsonlPath, _ := RunLogPaths(path, inv.RunID)
			if _, err := os.Stat(jsonlPath); os.IsNotExist(err) {
				inv.RunID = ""
				changed = true
			} else if err == nil && !runLogHasEvent(jsonlPath) {
				// Empty, truncated before its first event, or not a log at
				// all: revisit would replay nothing and call it a success.
				inv.RunID = ""
				changed = true
				addPendingWarnings([]string{fmt.Sprintf("tangsible: the saved run data of %s (%s) holds no readable event and is left out: %s", h.Playbook+h.Role, inv.Time, jsonlPath)})
			}
		}
	}

	if !changed {
		return cfg, nil
	}
	return cfg, WriteState(path, cfg)
}

// runLogHasEvent reports whether the run log at path has at least one line
// that is an event (a JSON object with an "_event" field), looking at no more
// than its first few lines: a log that starts with garbage is not one.
func runLogHasEvent(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true // not ours to judge: the caller only asks about files it found
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	for range 50 {
		line, err := r.ReadBytes('\n')
		var ev struct {
			Event string `json:"_event"`
		}
		if json.Unmarshal(bytes.TrimSpace(line), &ev) == nil && ev.Event != "" {
			return true
		}
		if err != nil {
			return false
		}
	}
	return false
}
