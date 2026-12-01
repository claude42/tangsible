package eeinit

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// sshTarget is the pseudo variable plugin ScanRemotePlays reports and the
// rule below answers: a play that reaches hosts other than the controller
// needs an ssh client, which a bare distribution base (fedora) lacks and the
// community images carry.
const sshTarget = "ssh-target"

func init() {
	Rules = append(Rules, Rule{Plugin: sshTarget, Kind: "variable",
		System:   []string{"openssh-clients [platform:rpm]", "openssh-client [platform:dpkg]"},
		Binaries: []string{"ssh"},
		Why:      "ansible reaches remote hosts through the ssh command"})
}

// ScanRemotePlays reports the plays of one YAML file that need an ssh
// client: hosts: other than the controller, no connection: local, and no
// connection: naming another plugin. The inventory is not read, so a group
// whose hosts all have another connection still counts: a surplus client
// costs little, a missing one fails the first run. A file that is not a
// playbook yields nothing.
func ScanRemotePlays(path string, data []byte) []Plugin {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.SequenceNode {
		return nil
	}
	var out []Plugin
	for _, play := range root.Content {
		h := value(play, "hosts")
		if play.Kind != yaml.MappingNode || h == nil || hostsLocal(h) || runsLocally(play) {
			continue
		}
		if c := value(play, "connection"); c != nil && c.Kind == yaml.ScalarNode && !sshConnection(c.Value) {
			continue
		}
		label := "hosts"
		if h.Kind == yaml.ScalarNode {
			label = "hosts: " + h.Value
		}
		out = append(out, Plugin{Kind: "variable", FQCN: sshTarget, Label: label, Loc: fmt.Sprintf("%s:%d", path, h.Line)})
	}
	return out
}

func sshConnection(name string) bool {
	switch name {
	case "ssh", "ansible.builtin.ssh", "smart", "paramiko", "paramiko_ssh", "ansible.netcommon.libssh":
		return true
	}
	return false
}
