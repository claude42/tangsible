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
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// lastKeyRe picks the key out of the BurntSushi decoder's type errors:
// 'toml: line 5 (last key "colors.background"): incompatible types: ...'.
var lastKeyRe = regexp.MustCompile(`\(last key "([^"]+)"\)`)

// decodeTolerant decodes the TOML file at path into v (a pointer to a
// struct). A value of the wrong type (color_scheme = 7) costs only that key:
// it is dropped, the rest of the file still applies, and the dropped keys
// are returned so the caller can warn. Anything else - a syntax error, or a
// type error that names no key we can remove - is an error as before, with v
// left at its zero value.
func decodeTolerant(path string, v any) (md toml.MetaData, dropped []string, err error) {
	md, err = toml.DecodeFile(path, v)
	if err == nil {
		return md, nil, nil
	}
	zero := func() { reflect.ValueOf(v).Elem().SetZero() }
	var perr toml.ParseError
	if errors.As(err, &perr) { // not valid TOML: nothing to salvage
		zero()
		return md, nil, err
	}
	first := err
	generic := map[string]any{}
	if _, gerr := toml.DecodeFile(path, &generic); gerr != nil {
		zero()
		return md, nil, first
	}
	for range 100 {
		m := lastKeyRe.FindStringSubmatch(err.Error())
		if m == nil || !deleteKeyPath(generic, strings.Split(m[1], ".")) {
			zero()
			return md, nil, first
		}
		dropped = append(dropped, m[1])
		var buf bytes.Buffer
		if eerr := toml.NewEncoder(&buf).Encode(generic); eerr != nil {
			zero()
			return md, nil, first
		}
		zero()
		if md, err = toml.Decode(buf.String(), v); err == nil {
			return md, dropped, nil
		}
	}
	zero()
	return md, nil, first
}

// deleteKeyPath removes the value at the dotted path from m, reporting
// whether there was one.
func deleteKeyPath(m map[string]any, path []string) bool {
	if len(path) == 0 {
		return false
	}
	if len(path) == 1 {
		if _, ok := m[path[0]]; !ok {
			return false
		}
		delete(m, path[0])
		return true
	}
	sub, ok := m[path[0]].(map[string]any)
	return ok && deleteKeyPath(sub, path[1:])
}

// warnParse says, once however often the file is read, that path could not
// be parsed at all. Queued rather than printed: the file is read again and
// again during start-up, and the warning belongs after the screen.
func warnParse(path string, err error) {
	addPendingWarnings([]string{fmt.Sprintf("tangsible: couldn't parse %s: %v", path, err)})
}

// warnDropped says which keys of path were ignored for holding a value of the wrong type.
func warnDropped(path string, keys []string) {
	for _, k := range keys {
		addPendingWarnings([]string{fmt.Sprintf("tangsible: %s: %s has a value of the wrong type and is ignored", path, k)})
	}
}
