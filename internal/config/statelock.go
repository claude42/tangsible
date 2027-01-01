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
	"os"
	"path/filepath"
	"syscall"
)

// withStateLock runs f holding an exclusive advisory lock on state.toml's
// sibling lock file. Every change of the history reads the file, edits it and
// writes it back: two tangsible processes doing that at once (a parallel
// build starting several runs in one project) would each write back a file
// missing the other's record. The lock serializes them; the rename in
// WriteState still keeps a reader from ever seeing half a file. The lock file
// is in runs/ (already ignored by version control, and never listed). A lock
// that cannot be had (read-only directory, no flock) is not an error: f runs
// without it, as before.
func withStateLock(path string, f func() error) error {
	if err := EnsureParentDir(path); err != nil {
		return f() // WriteState will report it
	}
	dir := RunsDir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return f()
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".state.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return f()
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return f()
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	return f()
}
