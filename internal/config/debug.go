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
	"strings"
)

// DebugBackends are the accepted [debug] backend values
// (design-docs/DebugHooks.md): "repl" drives ansible-core's own task debugger
// through a shadow copy spliced with debugger: always; "hooks" runs
// ansible-playbook under the embedded launcher that hooks the strategy layer;
// "auto" is "hooks" when the launcher says the installed ansible-core is one
// it can hook, else "repl" (decided once, when the session is prepared).
var DebugBackends = []string{"repl", "hooks", "auto"}

// DebugBackendDefault is the backend used when nothing says otherwise.
const DebugBackendDefault = "repl"

// DebugBackendEnv overrides [debug] backend for one run.
const DebugBackendEnv = "TANGSIBLE_DEBUG_BACKEND"

// DebugBackend is the debug backend to use: $TANGSIBLE_DEBUG_BACKEND, else
// cfg's [debug] backend, else DebugBackendDefault. An unknown value falls back
// to the default (settingswarn.go reports one in a config file).
func DebugBackend(cfg SettingsConfig) string {
	for _, v := range []string{os.Getenv(DebugBackendEnv), cfg.Debug.Backend} {
		if v = strings.ToLower(strings.TrimSpace(v)); containsString(DebugBackends, v) {
			return v
		}
	}
	return DebugBackendDefault
}
