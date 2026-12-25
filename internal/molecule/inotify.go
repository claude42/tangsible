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

package molecule

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// InotifyPerContainer is how many inotify instances one systemd container
// takes of its user's limit (measured: 7 with Debian 13's systemd). An
// estimate, and the reason the warning below says "about".
const InotifyPerContainer = 7

// inotifyWarnFraction is the share of the limit from which a run is warned
// about.
const inotifyWarnFraction = 0.8

// SystemdPlatforms counts the platforms of a scenario that run systemd as
// their init (`systemd: always` or true), the ones that take inotify
// instances; platform, if not empty, restricts it to that platform (-p). Like
// Platforms it falls back to the base config, and it counts 0 when nothing can
// be told.
func SystemdPlatforms(roleDir, scenario, platform string) int {
	file := filepath.Join(ScenarioDir(roleDir, scenario), "molecule.yml")
	n, present := countSystemd(file, platform)
	if !present {
		if base := baseConfig(roleDir); base != "" {
			n, _ = countSystemd(base, platform)
		}
	}
	return n
}

// InotifyEstimate is the instances the largest jobs scenarios of systemdCounts
// (their systemd platforms each) take when they run at the same time.
func InotifyEstimate(systemdCounts []int, jobs int) int {
	c := append([]int(nil), systemdCounts...)
	sort.Sort(sort.Reverse(sort.IntSlice(c)))
	total := 0
	for i := 0; i < len(c) && i < jobs; i++ {
		total += c[i]
	}
	return total * InotifyPerContainer
}

// InotifyWarning is the warning for a run that is estimated to take estimate
// instances while inUse are taken already, of limit; "" when it fits well
// (or the limit is unknown: 0).
func InotifyWarning(estimate, inUse, limit int) string {
	if limit <= 0 || float64(estimate+inUse) <= inotifyWarnFraction*float64(limit) {
		return ""
	}
	return fmt.Sprintf("tangsible: this run may take about %d inotify instances of the %d your user is allowed (fs.inotify.max_user_instances; %d are in use now). When systemd containers run out of them, services fail to start at random.\n"+
		"Raise it: echo 'fs.inotify.max_user_instances = 1024' | sudo tee /etc/sysctl.d/90-inotify.conf && sudo sysctl --system\n"+
		"or run fewer scenarios at once (-j).",
		estimate, limit, inUse)
}

// InotifyLimit reads the user's limit; 0 when it can't be read (not Linux).
func InotifyLimit() int {
	b, err := os.ReadFile("/proc/sys/fs/inotify/max_user_instances")
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// InotifyInUse counts the inotify instances the processes of the current
// user hold, as far as /proc shows them.
func InotifyInUse() int {
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	uid := os.Getuid()
	total := 0
	for _, p := range procs {
		if p.Name() == "" || p.Name()[0] < '0' || p.Name()[0] > '9' {
			continue
		}
		dir := "/proc/" + p.Name()
		if st, err := os.Stat(dir); err != nil || !ownedBy(st, uid) {
			continue
		}
		fds, err := os.ReadDir(dir + "/fd")
		if err != nil {
			continue
		}
		for _, fd := range fds {
			if l, err := os.Readlink(dir + "/fd/" + fd.Name()); err == nil && l == "anon_inode:inotify" {
				total++
			}
		}
	}
	return total
}

// ownedBy reports whether st says the file belongs to uid.
func ownedBy(st os.FileInfo, uid int) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(sys.Uid) == uid
}
