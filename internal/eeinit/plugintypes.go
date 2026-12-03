package eeinit

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Plugin types a collection can supply that are named in configuration, not
// in a task: the inventory plugin of a dynamic inventory file, and the
// callback, strategy, cache and become plugins of ansible.cfg (become and
// strategy also as keys in YAML, see pluginKeys). Only fully qualified names
// outside ansible.builtin are looked at: the collection is in the name, so
// no host lookup is needed, and ConfigNeeded adds it to dependencies.galaxy.

// ScanInventoryPlugin finds `plugin: ns.coll.name` at the top of an inventory
// plugin's configuration file (aws_ec2.yml and the like).
func ScanInventoryPlugin(path string, data []byte) []Plugin {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	m := doc.Content[0]
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if k.Value != "plugin" || v.Kind != yaml.ScalarNode {
			continue
		}
		if coll, ok := fqcnCollection(strings.TrimSpace(v.Value)); ok && !builtinCollections[coll] {
			return []Plugin{{Kind: "inventory", FQCN: strings.TrimSpace(v.Value), Label: strings.TrimSpace(v.Value), Loc: nodeLoc(path, k), Controller: true}}
		}
	}
	return nil
}

// cfgKinds are the ansible.cfg settings that name plugins, by key (in any
// section: [defaults] and [privilege_escalation] are the real ones).
var cfgKinds = map[string]string{
	"callbacks_enabled": "callback", "callback_whitelist": "callback", "stdout_callback": "callback",
	"strategy": "strategy", "fact_caching": "cache", "become_method": "become",
}

// ScanAnsibleCfg reads an ansible.cfg: the fully qualified plugins its
// settings name, and the inventory sources it names (paths as written).
func ScanAnsibleCfg(path string, data []byte) (plugins []Plugin, inventory []string) {
	for n, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' || line[0] == '[' {
			continue
		}
		i := strings.IndexAny(line, "=:")
		if i < 0 {
			continue
		}
		key, val := strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
		if key == "inventory" {
			for _, p := range strings.Split(val, ",") {
				if p = strings.TrimSpace(p); p != "" {
					inventory = append(inventory, p)
				}
			}
			continue
		}
		kind := cfgKinds[key]
		if kind == "" {
			continue
		}
		for _, name := range strings.Split(val, ",") {
			name = strings.TrimSpace(name)
			if coll, ok := fqcnCollection(name); ok && !builtinCollections[coll] {
				plugins = append(plugins, Plugin{Kind: kind, FQCN: name, Label: name, Loc: path + ":" + strconv.Itoa(n+1), Controller: true})
			}
		}
	}
	return plugins, inventory
}

// maxInventoryFiles bounds the walk below.
const maxInventoryFiles = 300

// inventoryFiles lists the YAML files that may configure an inventory plugin:
// those directly in dir (the playbook's), and under dir/inventory,
// dir/inventories and the inventory paths of ansible.cfg (relative to base),
// without group_vars/host_vars. Not the inventory given with -i, which ee init
// is never told.
func inventoryFiles(dir, base string, cfgInventory []string) []string {
	var files []string
	seen := map[string]bool{}
	add := func(p string) {
		if seen[p] || len(files) >= maxInventoryFiles {
			return
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".yml", ".yaml":
			seen[p] = true
			files = append(files, p)
		}
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				add(filepath.Join(dir, e.Name()))
			}
		}
	}
	roots := []string{filepath.Join(dir, "inventory"), filepath.Join(dir, "inventories")}
	for _, p := range cfgInventory {
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		roots = append(roots, p)
	}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if e.IsDir() {
				if n := e.Name(); n == "group_vars" || n == "host_vars" || (strings.HasPrefix(n, ".") && p != root) {
					return filepath.SkipDir
				}
				return nil
			}
			add(p)
			return nil
		})
	}
	return files
}
