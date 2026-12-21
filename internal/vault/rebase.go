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

package vault

import (
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
)

// RebaseArgs is the arguments of "tangsible vault" for a run that moves from
// cwd to root (design-docs/ProjectRoot.md): the file it works on and the
// password files are written relative to root when they lie inside it. The
// file is rebased even if it does not exist yet, as vault creates it.
func RebaseArgs(args []string, cwd, root string) []string {
	out := config.RebaseArgs(args, cwd, root) // -i, --vault-id, --vault-password-file, ...
	var rest []string
	var restAt []int // rest[k] is out[restAt[k]]
	for i := 0; i < len(out); i++ {
		a := out[i]
		switch {
		case a == "--new-password-file" && i+1 < len(out):
			i++
			out[i] = config.RebasePath(out[i], cwd, root)
		case strings.HasPrefix(a, "--new-password-file="):
			out[i] = "--new-password-file=" + config.RebasePath(strings.TrimPrefix(a, "--new-password-file="), cwd, root)
		case a == "--encrypt-vault-id", a == "--vault-id", a == "--vault-password-file", a == "--vault-pass-file":
			i++ // the value belongs to the flag
		case a == "--rekey", a == "-a", a == "--all", a == "-n", a == "--dry-run", a == "-y", a == "--yes",
			a == "--ask-new-password", a == "--ask-vault-pass", a == "--ask-vault-password":
		default:
			rest = append(rest, a)
			restAt = append(restAt, i)
		}
	}
	if k := config.PositionalIndex(rest, 0); k >= 0 {
		out[restAt[k]] = config.RebaseTyped(out[restAt[k]], cwd, root)
	}
	return out
}
