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

// Package debughooks is debug mode's hook backend (design-docs/DebugHooks.md):
// an embedded Python launcher that runs ansible-playbook in-process with hooks
// on ansible's strategy layer, and the Go side that talks to it. This file
// holds the launcher; its protocol is documented at the top of launcher.py and
// tested, against every ansible-core series we support, by tests/ (run with
// the interpreter of ansible-playbook: see CLAUDE.md "Commands").
package debughooks

import _ "embed"

// Script is the source of launcher.py. Run it as
// `python3 -c <Script> [ansible-playbook arguments]` under the interpreter of
// the user's ansible-playbook, with TANGSIBLE_HOOK_FDS (and optionally
// TANGSIBLE_HOOK_STOPS) set.
//
//go:embed launcher.py
var Script string
