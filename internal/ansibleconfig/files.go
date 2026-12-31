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

package ansibleconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Without an ansible-config on the host (the tools may be in an execution
// environment only) the settings tangsible needs are read the way ansible
// reads them: the environment first, then the first configuration file found
// (ANSIBLE_CONFIG, ./ansible.cfg, ~/.ansible.cfg, /etc/ansible/ansible.cfg).
// Only a setting that is configured gets an entry; the callers treat a
// missing one as "default". Only the settings in `known` are read: the ones
// whose paths must be mounted into a container, and the ones that say where
// roles, collections and the inventory are. files_test.go compares this with
// the real ansible-config where there is one.

type valueKind int

const (
	kindString        valueKind = iota
	kindPath                    // a path: relative to the file that names it
	kindPathList                // a colon-separated list of paths
	kindPathCommaList           // a comma-separated list of paths
)

type knownSetting struct {
	name string
	kind valueKind
	envs []string
	ini  []string // keys in [defaults], the first one set wins
}

var known = []knownSetting{
	{"CACHE_PLUGIN", kindString, []string{"ANSIBLE_CACHE_PLUGIN"}, []string{"fact_caching"}},
	{"CACHE_PLUGIN_CONNECTION", kindString, []string{"ANSIBLE_CACHE_PLUGIN_CONNECTION"}, []string{"fact_caching_connection"}},
	{"DEFAULT_LOG_PATH", kindPath, []string{"ANSIBLE_LOG_PATH"}, []string{"log_path"}},
	{"DEFAULT_ROLES_PATH", kindPathList, []string{"ANSIBLE_ROLES_PATH"}, []string{"roles_path"}},
	{"COLLECTIONS_PATHS", kindPathList, []string{"ANSIBLE_COLLECTIONS_PATH", "ANSIBLE_COLLECTIONS_PATHS"}, []string{"collections_path", "collections_paths"}},
	{"DEFAULT_HOST_LIST", kindPathCommaList, []string{"ANSIBLE_INVENTORY"}, []string{"inventory"}},
}

// FromFiles reads the known settings from env and the configuration file.
// getenv, readFile and worldWritable are the process's, passed in so tests
// can supply their own.
func FromFiles(cwd, home string, getenv func(string) string, readFile func(string) ([]byte, error), worldWritable func(string) bool) []Entry {
	cfgFile, defaults := findConfig(cwd, home, getenv, readFile, worldWritable)
	var out []Entry
	for _, s := range known {
		var raw, origin string
		fromFile := false
		for _, e := range s.envs {
			if v := getenv(e); v != "" {
				raw, origin = v, "env: "+e
				break
			}
		}
		if origin == "" {
			for _, k := range s.ini {
				if v, ok := defaults[k]; ok && v != "" {
					raw, origin, fromFile = v, cfgFile, true
					break
				}
			}
		}
		if origin == "" {
			continue
		}
		base := cwd
		if fromFile {
			base = filepath.Dir(cfgFile)
		}
		if b := encode(s.kind, raw, base, home); b != nil {
			out = append(out, Entry{Name: s.name, Origin: origin, Value: b})
		}
	}
	return out
}

// FromEnvironment is FromFiles for this process.
func FromEnvironment() []Entry {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	return FromFiles(cwd, home, os.Getenv, os.ReadFile, func(dir string) bool {
		fi, err := os.Stat(dir)
		return err == nil && fi.Mode().Perm()&0o002 != 0
	})
}

// findConfig returns the first configuration file that exists and its
// [defaults] section. Like ansible, it skips ./ansible.cfg in a
// world-writable directory.
func findConfig(cwd, home string, getenv func(string) string, readFile func(string) ([]byte, error), worldWritable func(string) bool) (string, map[string]string) {
	var candidates []string
	if p := getenv("ANSIBLE_CONFIG"); p != "" {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			p = filepath.Join(p, "ansible.cfg")
		}
		candidates = append(candidates, p)
	}
	if !worldWritable(cwd) {
		candidates = append(candidates, filepath.Join(cwd, "ansible.cfg"))
	}
	if home != "" {
		candidates = append(candidates, filepath.Join(home, ".ansible.cfg"))
	}
	candidates = append(candidates, "/etc/ansible/ansible.cfg")
	for _, c := range candidates {
		if b, err := readFile(c); err == nil {
			return c, parseDefaults(string(b))
		}
	}
	return "", nil
}

// parseDefaults returns the keys of the [defaults] section of an INI text:
// "key = value" or "key: value", whole-line comments starting with # or ;, and
// inline comments introduced by white space and ; (ansible's parser takes
// only that one, so "# x" after a value stays part of it).
func parseDefaults(text string) map[string]string {
	out := map[string]string{}
	in := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			in = strings.HasPrefix(line, "[defaults]")
			continue
		}
		if !in {
			continue
		}
		i := strings.IndexAny(line, "=:")
		if i < 0 {
			continue
		}
		key := strings.TrimSpace(line[:i])
		val := strings.TrimSpace(line[i+1:])
		for j := 1; j < len(val); j++ {
			if val[j] == ';' && (val[j-1] == ' ' || val[j-1] == '\t') {
				val = strings.TrimSpace(val[:j])
				break
			}
		}
		out[key] = val
	}
	return out
}

func encode(kind valueKind, raw, base, home string) json.RawMessage {
	var v any
	switch kind {
	case kindString:
		v = raw
	case kindPath:
		v = absolute(raw, base, home)
	case kindPathList, kindPathCommaList:
		sep := ":"
		if kind == kindPathCommaList {
			sep = ","
		}
		paths := []string{}
		for _, p := range strings.Split(raw, sep) {
			if p = strings.TrimSpace(p); p != "" {
				paths = append(paths, absolute(p, base, home))
			}
		}
		v = paths
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// absolute expands ~ and $VAR and makes a relative path absolute against base.
func absolute(p, base, home string) string {
	p = os.ExpandEnv(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return filepath.Clean(p)
}
