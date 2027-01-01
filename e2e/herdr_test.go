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

//go:build e2e

package e2e

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeHerdr stands in for herdr's socket: it returns the socket's path and a
// function giving the calls so far, in order, as "state message" or "release".
func fakeHerdr(t *testing.T) (sock string, got func() []string) {
	t.Helper()
	// Not in t.TempDir(): on macOS its path alone is near the 104 bytes a
	// socket's path may have, and bind fails with "invalid argument".
	dir, err := os.MkdirTemp("/tmp", "herdr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock = filepath.Join(dir, "herdr.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	var calls []string // "state message" or "release", in order
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				line, _ := bufio.NewReader(c).ReadBytes('\n')
				var req struct {
					Method string `json:"method"`
					Params struct {
						State   string `json:"state"`
						Message string `json:"message"`
					} `json:"params"`
				}
				if json.Unmarshal(line, &req) == nil {
					mu.Lock()
					if req.Method == "pane.release_agent" {
						calls = append(calls, "release")
					} else {
						calls = append(calls, strings.TrimSpace(req.Params.State+" "+req.Params.Message))
					}
					mu.Unlock()
				}
				c.Write([]byte(`{"id":"tangsible","result":{}}` + "\n"))
			}(c)
		}
	}()
	got = func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), calls...)
	}

	return sock, got
}
