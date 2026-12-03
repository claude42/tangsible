package eeinit

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ScanVariableKeys finds the variables the rules name (Rules, Kind
// "variable", such as ansible_password) set as a key anywhere in a YAML
// file: play vars, group_vars, host_vars, a YAML inventory. The value is not
// looked at, so a password in a vault-encrypted file (which doesn't parse)
// goes unseen. The exception is the keys that name a plugin (pluginKeys:
// connection, become method, strategy), whose value is no secret (a rule may
// name it, and a collection's plugin needs the collection).
func ScanVariableKeys(path string, data []byte) []Plugin {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	var out []Plugin
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				k := n.Content[i]
				if _, ok := ruleFor("variable", k.Value); ok {
					out = append(out, Plugin{Kind: "variable", FQCN: k.Value, Label: k.Value, Loc: nodeLoc(path, k), Controller: true})
				} else if kind, name := pluginKey(k, n.Content[i+1]); name != "" {
					// the value rule (winrm needs pywinrm) and, for a collection's
					// plugin, the collection itself (ConfigNeeded)
					if _, ok := ruleFor("variable", "ansible_connection="+name); ok && kind == "connection" {
						out = append(out, Plugin{Kind: "variable", FQCN: "ansible_connection=" + name, Label: "ansible_connection=" + name, Loc: nodeLoc(path, k), Controller: true})
					}
					if coll, ok := fqcnCollection(name); ok && !builtinCollections[coll] {
						out = append(out, Plugin{Kind: kind, FQCN: name, Label: name, Loc: nodeLoc(path, k), Controller: true})
					}
				}
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc.Content[0])
	return out
}

// connectionAliases are the short names ansible redirects to a collection's
// connection plugin.
var connectionAliases = map[string]string{
	"docker":  "community.docker.docker",
	"podman":  "containers.podman.podman",
	"kubectl": "kubernetes.core.kubectl",
}

// pluginKeys are the keys whose value names a plugin: ansible_connection and
// connection: (a connection plugin), become_method and ansible_become_method
// (a become plugin), strategy (a strategy plugin).
var pluginKeys = map[string]string{
	"ansible_connection": "connection", "connection": "connection",
	"become_method": "become", "ansible_become_method": "become",
	"strategy": "strategy",
}

// pluginKey is the kind and the plugin a pair like ansible_connection: x
// names, short names resolved and "ansible.builtin." dropped; "" for any
// other pair.
func pluginKey(key, val *yaml.Node) (kind, name string) {
	kind = pluginKeys[key.Value]
	if kind == "" || val.Kind != yaml.ScalarNode {
		return "", ""
	}
	name = strings.TrimPrefix(strings.TrimSpace(val.Value), "ansible.builtin.")
	if kind == "connection" {
		if full, ok := connectionAliases[name]; ok {
			name = full
		}
	}
	return kind, name
}

// varsFiles lists the files under dir/group_vars and dir/host_vars (a file
// or a directory of files each) that may be YAML.
func varsFiles(dir string) []string {
	var files []string
	for _, d := range []string{"group_vars", "host_vars"} {
		_ = filepath.WalkDir(filepath.Join(dir, d), func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case "", ".yml", ".yaml", ".json":
				files = append(files, path)
			}
			return nil
		})
	}
	return files
}
