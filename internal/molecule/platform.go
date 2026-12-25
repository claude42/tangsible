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

package molecule

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// PlatformArg is the platform named by -p/--platform-name among the options
// handed to `molecule test`, "" when there is none. The last one counts.
func PlatformArg(rest []string) string {
	platform := ""
	for i := 0; i < len(rest); i++ {
		switch a := rest[i]; {
		case (a == "-p" || a == "--platform-name") && i+1 < len(rest):
			i++
			platform = rest[i]
		case strings.HasPrefix(a, "--platform-name="):
			platform = strings.TrimPrefix(a, "--platform-name=")
		}
	}
	return platform
}

// platformsIn reads the platform names of a molecule config file. present is
// whether the file has a platforms list at all; ok is false when a name can't be
// told (a template or variable).
func platformsIn(file string) (names []string, present, ok bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, false, true
	}
	var cfg struct {
		Platforms []struct {
			Name string `yaml:"name"`
		} `yaml:"platforms"`
	}
	if yaml.Unmarshal(b, &cfg) != nil {
		return nil, false, false
	}
	for _, p := range cfg.Platforms {
		if p.Name == "" || strings.Contains(p.Name, "{{") || strings.Contains(p.Name, "${") {
			return nil, true, false
		}
		names = append(names, p.Name)
	}
	return names, len(cfg.Platforms) > 0, true
}

// baseConfig is the file Molecule merges under every scenario's molecule.yml
// (its own lookup, util.lookup_config_file): .config/molecule/config.yml in the
// root of the version-controlled tree around roleDir, else in the home
// directory. "" when there is none.
func baseConfig(roleDir string) string {
	const rel = ".config/molecule/config.yml"
	home, _ := os.UserHomeDir()
	root := home
	for dir, _ := filepath.Abs(roleDir); dir != "" && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		found := false
		for _, vcs := range []string{".git", ".hg", ".svn"} {
			if _, err := os.Stat(filepath.Join(dir, vcs)); err == nil {
				found = true
			}
		}
		if found {
			root = dir
			break
		}
	}
	for _, d := range []string{root, home} {
		if d == "" {
			continue
		}
		if st, err := os.Stat(filepath.Join(d, rel)); err == nil && !st.IsDir() {
			return filepath.Join(d, rel)
		}
	}
	return ""
}

// Platforms lists the names of the platforms of a scenario: those of its
// molecule.yml, or, when that has none, those of the base config Molecule
// merges it into. known is false when they can't be told - no platforms
// anywhere, a name that is a template - and Molecule then has to decide.
func Platforms(roleDir, scenario string) (names []string, known bool) {
	names, present, ok := platformsIn(filepath.Join(ScenarioDir(roleDir, scenario), "molecule.yml"))
	if !ok {
		return nil, false
	}
	if !present {
		base := baseConfig(roleDir)
		if base == "" {
			return nil, false
		}
		if names, present, ok = platformsIn(base); !ok {
			return nil, false
		}
	}
	return names, present
}

// HasPlatform reports whether the scenario has a platform of that name, true
// when it can't be told (see Platforms).
func HasPlatform(roleDir, scenario, platform string) bool {
	names, known := Platforms(roleDir, scenario)
	if !known {
		return true
	}
	for _, n := range names {
		if n == platform {
			return true
		}
	}
	return false
}

// HasSeveralPlatforms says some scenario has more than one platform, so that
// naming one can make a difference.
func HasSeveralPlatforms(roleDir string, scenarios []string) bool {
	for _, sc := range scenarios {
		if names, known := Platforms(roleDir, sc); known && len(names) > 1 {
			return true
		}
	}
	return false
}

// RolePlatforms lists the platform names of all the scenarios, each once,
// sorted; those whose platforms can't be told are left out.
func RolePlatforms(roleDir string, scenarios []string) []string {
	seen := map[string]bool{}
	var all []string
	for _, sc := range scenarios {
		names, known := Platforms(roleDir, sc)
		if !known {
			continue
		}
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				all = append(all, n)
			}
		}
	}
	sort.Strings(all)
	return all
}

// scenarioConfig is what of a molecule.yml the parallel run needs.
type scenarioConfig struct {
	Driver struct {
		Name string `yaml:"name"`
	} `yaml:"driver"`
	Platforms []struct {
		Image         string `yaml:"image"`
		PreBuildImage *bool  `yaml:"pre_build_image"`
	} `yaml:"platforms"`
}

// readScenarioConfig reads one config file; ok false when it can't be read or parsed.
func readScenarioConfig(file string) (c scenarioConfig, ok bool) {
	b, err := os.ReadFile(file)
	if err != nil || yaml.Unmarshal(b, &c) != nil {
		return c, false
	}
	return c, true
}

// Driver is the name of the driver of a scenario: its molecule.yml's, else the
// base config's. "" when none says, or it can't be read; the caller then does
// not assume podman.
func Driver(roleDir, scenario string) string {
	if c, ok := readScenarioConfig(filepath.Join(ScenarioDir(roleDir, scenario), "molecule.yml")); ok && c.Driver.Name != "" {
		return c.Driver.Name
	}
	if base := baseConfig(roleDir); base != "" {
		if c, ok := readScenarioConfig(base); ok {
			return c.Driver.Name
		}
	}
	return ""
}

// PrebuiltImages are the images a scenario's platforms name that Molecule uses
// as they are (pre_build_image), without a template: what can be pulled before
// the scenario starts. The scenario's own platforms list wins over the base
// config's, as when Molecule merges them.
func PrebuiltImages(roleDir, scenario string) []string {
	c, ok := readScenarioConfig(filepath.Join(ScenarioDir(roleDir, scenario), "molecule.yml"))
	if !ok || len(c.Platforms) == 0 {
		base := baseConfig(roleDir)
		if base == "" {
			return nil
		}
		if c, ok = readScenarioConfig(base); !ok {
			return nil
		}
	}
	var images []string
	for _, p := range c.Platforms {
		if p.PreBuildImage != nil && *p.PreBuildImage && p.Image != "" && !strings.Contains(p.Image, "{{") && !strings.Contains(p.Image, "${") {
			images = append(images, p.Image)
		}
	}
	return images
}

// countSystemd counts the platforms of a molecule config file that run systemd
// (`systemd: always` or true), only the one named platform if it is not empty.
// present is whether the file has a platforms list at all.
func countSystemd(file, platform string) (n int, present bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0, false
	}
	var cfg struct {
		Platforms []struct {
			Name    string `yaml:"name"`
			Systemd any    `yaml:"systemd"`
		} `yaml:"platforms"`
	}
	if yaml.Unmarshal(b, &cfg) != nil {
		return 0, false
	}
	for _, p := range cfg.Platforms {
		if platform != "" && p.Name != platform {
			continue
		}
		switch v := p.Systemd.(type) {
		case bool:
			if v {
				n++
			}
		case string:
			if v == "always" || v == "true" {
				n++
			}
		}
	}
	return n, len(cfg.Platforms) > 0
}
