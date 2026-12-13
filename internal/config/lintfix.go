// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package config

import (
	"fmt"
	"strings"
)

// FixList is the value of [lint] fix: a string ("all", "none", or one rule id
// or tag) or a list of strings. Unset is nil; an empty list is not nil.
type FixList []string

// UnmarshalTOML accepts a string or an array of strings.
func (f *FixList) UnmarshalTOML(data any) error {
	switch v := data.(type) {
	case string:
		*f = FixList{v}
	case []any:
		out := FixList{}
		for _, e := range v {
			s, ok := e.(string)
			if !ok {
				return fmt.Errorf("[lint] fix: %v is not a string", e)
			}
			out = append(out, s)
		}
		*f = out
	default:
		return fmt.Errorf("[lint] fix: expected a string or a list of strings, got %T", data)
	}
	return nil
}

// FixArg turns a fix setting (or an ansible-lint write_list) into the
// argument of ansible-lint's --fix: "all" or an empty list is a bare "--fix",
// a list is "--fix=a,b". ok is false when nothing may be fixed: "none" as the
// last of the keywords, as ansible-lint reads the list.
func FixArg(list []string) (arg string, ok bool) {
	var items []string
	for _, e := range list {
		if e = strings.TrimSpace(e); e != "" {
			items = append(items, e)
		}
	}
	// ansible-lint: "none" drops everything before it; "all" then wins.
	for i := len(items) - 1; i >= 0; i-- {
		if items[i] == "none" {
			items = items[i+1:]
			if len(items) == 0 {
				return "", false
			}
			break
		}
	}
	for _, e := range items {
		if e == "all" {
			return "--fix", true
		}
	}
	if len(items) == 0 {
		return "--fix", true
	}
	return "--fix=" + strings.Join(items, ","), true
}
