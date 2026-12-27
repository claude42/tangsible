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

// Isolation of parallel scenarios (design-docs/Molecule.md, "Parallel runs"):
// scenarios of one project name their instances alike (debian13) and keep
// their files in one place, so each job gets its own podman storage and its
// own Molecule scenario directory. The storage sees the images of the user's
// own one, read-only, so nothing is pulled again.
package molecule

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Isolation hands out the environment of a job and takes its files away
// again.
type Isolation struct {
	base       string // <cache>/tangsible/jobs
	mainStore  string // the user's own podman storage, whose images are shared
	lockStarts bool   // this podman has the start race: create and destroy take turns
}

// raceFixedMajor and raceFixedMinor are the first podman release without the
// start race (design-docs/Molecule.md, "Parallel runs"): 5.5.2 shows it, 5.6.0
// does not.
const (
	raceFixedMajor = 5
	raceFixedMinor = 6
)

// StartRace reports whether a podman of this version can fail to start a
// container while another storage starts or removes its own. A version that
// cannot be read counts as affected: the lock only costs a little time.
func StartRace(version string) bool {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return true
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return true
	}
	return major < raceFixedMajor || (major == raceFixedMajor && minor < raceFixedMinor)
}

// NewIsolation prepares for jobs: it asks podman for the user's own storage
// (and its version) and removes what jobs of tangsible runs that died left
// behind. An error means the jobs cannot be isolated (no podman).
func NewIsolation() (*Isolation, error) {
	out, err := exec.Command("podman", "info", "--format", "{{.Store.GraphRoot}}|{{.Version.Version}}").Output()
	if err != nil {
		return nil, fmt.Errorf("podman: %w", err)
	}
	store, version, _ := strings.Cut(strings.TrimSpace(string(out)), "|")
	store = strings.TrimSpace(store)
	if store == "" {
		return nil, fmt.Errorf("podman does not say where its storage is")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	iso := &Isolation{base: filepath.Join(cache, "tangsible", "jobs"), mainStore: store, lockStarts: StartRace(version)}
	iso.sweep()
	return iso, nil
}

// storageConf is the containers-storage settings of a job. graphroot is the
// root user's, rootless_storage_path a rootless user's: for the latter
// graphroot is silently ignored, and the job would share the user's own
// containers.
func storageConf(dir, mainStore string) string {
	return fmt.Sprintf(`[storage]
driver = "overlay"
graphroot = %q
rootless_storage_path = %q
runroot = %q

[storage.options]
additionalimagestores = [%q]
`, filepath.Join(dir, "graph"), filepath.Join(dir, "graph"), filepath.Join(dir, "run"), mainStore)
}

// Env is what a job's molecule needs on top of the environment: its own
// storage and scenario directory. done removes them; it is safe to call once
// the job and everything it started is gone.
func (i *Isolation) Env(job int) (env []string, done func(), err error) {
	dir := filepath.Join(i.base, fmt.Sprintf("%d-%d", os.Getpid(), job))
	if err := os.MkdirAll(filepath.Join(dir, "run"), 0o700); err != nil {
		return nil, nil, err
	}
	conf := filepath.Join(dir, "storage.conf")
	if err := os.WriteFile(conf, []byte(storageConf(dir, i.mainStore)), 0o600); err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	env = []string{
		"CONTAINERS_STORAGE_CONF=" + conf,
		"MOLECULE_EPHEMERAL_DIRECTORY=" + filepath.Join(dir, "scenario"),
		EnvGalaxyLock + "=" + filepath.Join(i.base, "galaxy.lock"),
	}
	if i.lockStarts {
		env = append(env, EnvCreateLock+"="+filepath.Join(i.base, "create.lock"))
	}
	return env, func() { removeJobDir(dir) }, nil
}

// removeJobDir deletes a job's directory. The containers in its storage go
// first: nothing but that storage knows them, so deleting it under a running
// one would leave a process nobody can list or stop. What a rootless container
// wrote belongs to a user id of its own, which only podman's user namespace
// can remove.
func removeJobDir(dir string) {
	if conf := filepath.Join(dir, "storage.conf"); fileExists(conf) {
		rm := exec.Command("podman", "rm", "--all", "--force", "--time", "0")
		rm.Env = append(os.Environ(), "CONTAINERS_STORAGE_CONF="+conf)
		_ = rm.Run()
	}
	if err := exec.Command("podman", "unshare", "rm", "-rf", dir).Run(); err != nil {
		os.RemoveAll(dir)
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// sweep removes the directories of jobs whose tangsible is no longer there.
func (i *Isolation) sweep() {
	entries, err := os.ReadDir(i.base)
	if err != nil {
		return
	}
	for _, e := range entries {
		pid, _, ok := strings.Cut(e.Name(), "-")
		n, err := strconv.Atoi(pid)
		if !ok || err != nil || n == os.Getpid() {
			continue
		}
		if syscall.Kill(n, 0) == syscall.ESRCH {
			removeJobDir(filepath.Join(i.base, e.Name()))
		}
	}
}

// Prefetch pulls into the user's own storage the images the jobs would
// otherwise each pull into their own and throw away. Progress goes to w, a
// failed pull only says so: Molecule then pulls it itself, or fails as it
// would have.
func Prefetch(images []string, w io.Writer) {
	seen := map[string]bool{}
	for _, img := range images {
		if seen[img] {
			continue
		}
		seen[img] = true
		if exec.Command("podman", "image", "exists", img).Run() == nil {
			continue
		}
		fmt.Fprintf(w, "tangsible: pulling %s\n", img)
		cmd := exec.Command("podman", "pull", "--quiet", img)
		cmd.Stdout, cmd.Stderr = w, w
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(w, "tangsible: couldn't pull %s: %v\n", img, err)
		}
	}
}
