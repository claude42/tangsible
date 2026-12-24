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
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// EnvControl names the FIFO on which the live session tells the loop what to
// do with one scenario: a line `skip <scenario_index>`. A signal cannot say
// which scenario it means (design-docs/Molecule.md, "Parallel runs").
const EnvControl = "TANGSIBLE_TEST_CONTROL"

// running are the scenarios of this process that can be skipped, by their
// scenario_index; the value gets SIGUSR1 to skip.
var skippable = struct {
	sync.Mutex
	m map[int]chan os.Signal
}{m: map[int]chan os.Signal{}}

func registerScenario(index int, ch chan os.Signal) {
	skippable.Lock()
	skippable.m[index] = ch
	skippable.Unlock()
}

func unregisterScenario(index int) {
	skippable.Lock()
	delete(skippable.m, index)
	skippable.Unlock()
}

// skipScenario skips the scenario with that index if it runs, and reports
// whether it did.
func skipScenario(index int) bool {
	skippable.Lock()
	defer skippable.Unlock()
	ch, ok := skippable.m[index]
	if !ok {
		return false
	}
	select {
	case ch <- syscall.SIGUSR1:
	default:
	}
	return true
}

// serveControl reads the commands from the FIFO at path until the process ends.
// It opens the FIFO for reading and writing so that the open never blocks and
// the end of one writer is not the end of the stream.
func serveControl(path string) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if n, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "skip "); ok {
			if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
				skipScenario(i)
			}
		}
	}
}
