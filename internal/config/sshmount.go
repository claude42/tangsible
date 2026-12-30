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

// [execution_environment] ssh_mount replaced ssh_dir and ssh_known_hosts.
// A config file that still has one of the old keys, or an ssh_mount value
// that is not one of SSHMounts, stops tangsible at start-up
// (StartupErrors, checked by session.Main): ignoring the old key would
// give the user the default, which exposes more of ~/.ssh than the old key
// allowed ("ssh_known_hosts = false" meant nothing, "ssh_dir = true"
// read-only), and falling back from a typo would do the same.
package config

import (
	"fmt"
	"slices"
	"strings"
)

// The values of ssh_mount.
const (
	SSHMountOff         = "off"
	SSHMountKnownHosts  = "known_hosts"
	SSHMountDir         = "dir"
	SSHMountDirWritable = "dir_writable"
)

// SSHMounts are the accepted ssh_mount values.
var SSHMounts = []string{SSHMountOff, SSHMountKnownHosts, SSHMountDir, SSHMountDirWritable}

// startupErrors are the config mistakes that must stop the start, collected
// as the files are read (and printed by the caller of StartupErrors).
var startupErrors []string

// StartupErrors returns the messages for the config files read so far that
// tangsible must not start with, and none twice.
func StartupErrors() []string { return slices.Clone(startupErrors) }

func addStartupErrors(msgs []string) {
	for _, m := range msgs {
		if !slices.Contains(startupErrors, m) {
			startupErrors = append(startupErrors, m)
		}
	}
}

// sshMountErrors returns the messages for one parsed config file: path is
// its location.
func sshMountErrors(path string, cfg SettingsConfig) []string {
	e := cfg.ExecutionEnvironment
	var msgs []string
	if e.LegacySSHDir != nil || e.LegacySSHHost != nil {
		var old []string
		if e.LegacySSHDir != nil {
			old = append(old, "ssh_dir")
		}
		if e.LegacySSHHost != nil {
			old = append(old, "ssh_known_hosts")
		}
		use := SSHMountKnownHosts
		switch {
		case e.LegacySSHDir != nil && *e.LegacySSHDir:
			use = SSHMountDir
		case e.LegacySSHHost != nil && !*e.LegacySSHHost:
			use = SSHMountOff
		}
		msgs = append(msgs, fmt.Sprintf("tangsible: %s: [execution_environment] %s %s replaced by ssh_mount: use ssh_mount = %q (values: %s)",
			path, strings.Join(old, " and "), pluralIs(len(old)), use, strings.Join(SSHMounts, ", ")))
	}
	if v := strings.ToLower(strings.TrimSpace(e.SSHMount)); e.SSHMount != "" && !slices.Contains(SSHMounts, v) {
		msgs = append(msgs, fmt.Sprintf("tangsible: %s: invalid value %q for [execution_environment] ssh_mount (allowed: %s)",
			path, e.SSHMount, strings.Join(SSHMounts, ", ")))
	}
	return msgs
}

func pluralIs(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}
