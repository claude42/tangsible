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
	"strings"
	"testing"
)

func TestFileText(t *testing.T) {
	if got := FileText([]byte("a\nb\n")); got != "a\nb\n" {
		t.Errorf("short text = %q", got)
	}
	if got := FileText([]byte("a\x00b")); got != "" {
		t.Errorf("binary = %q, want empty", got)
	}
	long := strings.Repeat("0123456789\n", MaxFileBytes/11+10)
	got := FileText([]byte(long))
	if !strings.Contains(got, "[File cut: showing the first") || len(got) > MaxFileBytes+100 {
		t.Errorf("long text: len %d, tail %q", len(got), got[len(got)-80:])
	}
	if strings.Contains(got, "0123456789\n\n[") == false {
		t.Error("cut should end at a line boundary before the note")
	}
}

func TestIsVaultContent(t *testing.T) {
	if !IsVaultContent([]byte("$ANSIBLE_VAULT;1.1;AES256\n6162")) || IsVaultContent([]byte("a: 1\n")) {
		t.Error("IsVaultContent wrong")
	}
}
