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
// goes unseen.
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
				if _, ok := ruleFor("variable", n.Content[i].Value); ok {
					k := n.Content[i]
					out = append(out, Plugin{Kind: "variable", FQCN: k.Value, Label: k.Value, Loc: nodeLoc(path, k), Controller: true})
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
