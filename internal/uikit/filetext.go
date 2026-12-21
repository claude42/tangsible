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

package uikit

import (
	"bytes"
	"fmt"
)

// IsBinaryContent reports whether data looks like binary content rather
// than text - a NUL byte anywhere in the first 8000 bytes (git's own
// long-standing heuristic for the same question), same "documented, not
// chased to 100%" tolerance as the other content heuristics.
func IsBinaryContent(data []byte) bool {
	n := len(data)
	if n > 8000 {
		n = 8000
	}
	return bytes.IndexByte(data[:n], 0) != -1
}

// MaxFileBytes caps what a file page shows of one file (the File tab, the
// role file view).
const MaxFileBytes = 1 << 20

// VaultHeader starts a file ansible-vault encrypted as a whole.
const VaultHeader = "$ANSIBLE_VAULT;"

// IsVaultContent reports whether data is a whole-file ansible-vault file.
func IsVaultContent(data []byte) bool {
	return bytes.HasPrefix(data, []byte(VaultHeader))
}

// FileText is the text a file page shows for content: "" for binary
// content, else the content, cut at a line boundary to MaxFileBytes with a
// closing note when longer.
func FileText(content []byte) string {
	if IsBinaryContent(content) {
		return ""
	}
	if len(content) <= MaxFileBytes {
		return string(content)
	}
	cut := content[:MaxFileBytes]
	if i := bytes.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i+1]
	}
	return fmt.Sprintf("%s\n[File cut: showing the first %d of %d bytes]\n", cut, len(cut), len(content))
}
