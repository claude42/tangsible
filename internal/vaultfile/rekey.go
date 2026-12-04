package vaultfile

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/vaultcrypto"
)

// Rekey (design-docs/Rekey.md): a file's vaulted values encrypted again with
// another password. Pure: bytes in, bytes out.

// WholeFileName is the Name of the item of a file ansible-vault encrypted as
// a whole.
const WholeFileName = "(whole file)"

// RekeyStatus says what Rekey did with one vaulted value (or a whole file).
type RekeyStatus int

const (
	Rekeyed     RekeyStatus = iota // encrypted again with the new password
	AlreadyNew                     // the new password already opens it: nothing to do
	OtherID                        // another vault id than the one asked for: left alone
	NotOpened                      // this vault id, but the old password does not open it
	Unsupported                    // not understood (not a block scalar, ...): left alone
)

// RekeyItem is one vaulted value, or WholeFileName.
type RekeyItem struct {
	Name   string // the key, as a path for a nested value (db.password, list[2])
	Line   int    // 1-based; 0 for a whole file
	Status RekeyStatus
	Label  string // the vault id in the value's header, "" for the unlabeled format
	Detail string // for Unsupported: why
}

// RekeyResult is the new content (identical to the input when nothing was
// rekeyed) and what happened to each vaulted value.
type RekeyResult struct {
	Out   []byte
	Items []RekeyItem
}

// Count is the number of items with status s.
func (r RekeyResult) Count(s RekeyStatus) int {
	n := 0
	for _, it := range r.Items {
		if it.Status == s {
			n++
		}
	}
	return n
}

// sameID compares a vault id with a header's label: no label is the id
// "default" (as ansible's own password without a label, and what
// vaultcrypto.HeaderFor writes for it).
func sameID(label, id string) bool {
	norm := func(s string) string {
		if s == "" {
			return vaultcrypto.DefaultID
		}
		return s
	}
	return norm(label) == norm(id)
}

// Rekey encrypts again, with newPassword, every vaulted value of data (a YAML
// file with !vault values at any depth, or a file encrypted as a whole)
// whose vault id is id (see sameID) and which oldPassword opens. The vault
// id of a value stays; the rest of the file stays byte for byte, only the
// lines of the encrypted text change. Every new value is decrypted again
// before Rekey returns; an error means nothing is to be written.
func Rekey(data []byte, id, oldPassword, newPassword string) (RekeyResult, error) {
	if bytes.HasPrefix(data, []byte("$ANSIBLE_VAULT;")) {
		return rekeyWholeFile(data, id, oldPassword, newPassword)
	}
	return rekeyValues(data, id, oldPassword, newPassword)
}

// decide is the part both shapes share: what to do with the vault text vs.
func decide(vs, id, oldPassword, newPassword string) (status RekeyStatus, label, plain, detail string) {
	label, err := vaultcrypto.Label(vs)
	if err != nil {
		return Unsupported, "", "", err.Error()
	}
	if !sameID(label, id) {
		return OtherID, label, "", ""
	}
	if _, err := vaultcrypto.Decrypt(vs, newPassword); err == nil {
		return AlreadyNew, label, "", ""
	}
	plain, err = vaultcrypto.Decrypt(vs, oldPassword)
	switch {
	case err == nil:
		return Rekeyed, label, plain, ""
	case errors.Is(err, vaultcrypto.ErrHMACMismatch):
		return NotOpened, label, "", ""
	default:
		return Unsupported, label, "", err.Error()
	}
}

// encryptAgain is plain encrypted under newPassword with label, checked.
func encryptAgain(plain, newPassword, label string) (string, error) {
	vs, err := vaultcrypto.EncryptLabeled(plain, newPassword, label)
	if err != nil {
		return "", err
	}
	back, err := vaultcrypto.Decrypt(vs, newPassword)
	if err != nil || back != plain {
		return "", errors.New("the new value does not decrypt to the old one")
	}
	return vs, nil
}

func rekeyWholeFile(data []byte, id, oldPassword, newPassword string) (RekeyResult, error) {
	res := RekeyResult{Out: data}
	status, label, plain, detail := decide(string(data), id, oldPassword, newPassword)
	res.Items = []RekeyItem{{Name: WholeFileName, Status: status, Label: label, Detail: detail}}
	if status != Rekeyed {
		return res, nil
	}
	vs, err := encryptAgain(plain, newPassword, label)
	if err != nil {
		return RekeyResult{}, err
	}
	res.Out = []byte(vs + "\n")
	return res, nil
}

type vaultNode struct {
	node *yaml.Node
	name string
}

// vaultNodes lists the !vault scalars below n, in document order.
func vaultNodes(n *yaml.Node, path string, out *[]vaultNode) {
	switch n.Kind {
	case yaml.DocumentNode:
		for _, c := range n.Content {
			vaultNodes(c, path, out)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			name := n.Content[i].Value
			if path != "" {
				name = path + "." + name
			}
			vaultNodes(n.Content[i+1], name, out)
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			vaultNodes(c, fmt.Sprintf("%s[%d]", path, i), out)
		}
	case yaml.ScalarNode:
		if n.Tag == vaultTag {
			*out = append(*out, vaultNode{n, path})
		}
	}
}

func indentOf(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }

// blockBody finds the lines of the encrypted text of a block scalar whose
// header ("key: !vault |") is on the line with the 1-based number line: the
// 0-based line range [from, to) and the indentation. It is checked against
// the value the parser read, so a layout it does not understand is not
// edited.
func blockBody(lines []string, line int, value string) (from, to int, indent string, ok bool) {
	from = line // the line after the header, 0-based
	if from >= len(lines) || strings.TrimSpace(lines[from]) == "" {
		return 0, 0, "", false
	}
	width := indentOf(lines[from])
	to = from
	for to < len(lines) && strings.TrimSpace(lines[to]) != "" && indentOf(lines[to]) >= width {
		to++
	}
	var body []string
	for _, l := range lines[from:to] {
		body = append(body, strings.TrimSpace(l))
	}
	if strings.Join(body, "\n") != strings.TrimRight(value, "\n") {
		return 0, 0, "", false
	}
	return from, to, lines[from][:width], true
}

func rekeyValues(data []byte, id, oldPassword, newPassword string) (RekeyResult, error) {
	res := RekeyResult{Out: data}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return RekeyResult{}, fmt.Errorf("not valid YAML: %w", err)
	}
	var nodes []vaultNode
	vaultNodes(&doc, "", &nodes)

	type edit struct {
		from, to int
		text     []string
	}
	var edits []edit
	plains := map[string]string{}
	lines := strings.Split(string(data), "\n")
	for _, vn := range nodes {
		status, label, plain, detail := decide(vn.node.Value, id, oldPassword, newPassword)
		item := RekeyItem{Name: vn.name, Line: vn.node.Line, Status: status, Label: label, Detail: detail}
		if status == Rekeyed {
			from, to, indent, ok := blockBody(lines, vn.node.Line, vn.node.Value)
			if !ok || vn.node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
				item.Status, item.Detail = Unsupported, "not a block value (!vault |) in the layout ansible-vault writes"
			} else {
				vs, err := encryptAgain(plain, newPassword, label)
				if err != nil {
					return RekeyResult{}, fmt.Errorf("%s: %w", vn.name, err)
				}
				var text []string
				for _, l := range strings.Split(vs, "\n") {
					text = append(text, indent+l)
				}
				edits = append(edits, edit{from, to, text})
				plains[vn.name] = plain
			}
		}
		res.Items = append(res.Items, item)
	}
	if len(edits) == 0 {
		return res, nil
	}
	for i := len(edits) - 1; i >= 0; i-- { // from the end, so the line numbers hold
		e := edits[i]
		lines = append(lines[:e.from], append(append([]string{}, e.text...), lines[e.to:]...)...)
	}
	res.Out = []byte(strings.Join(lines, "\n"))
	return res, verifyRekeyed(res, nodes, plains, newPassword)
}

// verifyRekeyed reads the new content again: every value that was rekeyed
// must be there, opening with the new password and saying what it said.
func verifyRekeyed(res RekeyResult, before []vaultNode, plains map[string]string, newPassword string) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(res.Out, &doc); err != nil {
		return fmt.Errorf("the new content is not valid YAML: %w", err)
	}
	var after []vaultNode
	vaultNodes(&doc, "", &after)
	if len(after) != len(before) {
		return errors.New("the new content has a different number of vaulted values")
	}
	for i, it := range res.Items {
		if it.Status != Rekeyed {
			if after[i].node.Value != before[i].node.Value {
				return fmt.Errorf("%s changed though it was left alone", it.Name)
			}
			continue
		}
		if after[i].name != it.Name {
			return fmt.Errorf("%s moved", it.Name)
		}
		got, err := vaultcrypto.Decrypt(after[i].node.Value, newPassword)
		if err != nil {
			return fmt.Errorf("%s does not open with the new password: %w", it.Name, err)
		}
		if got != plains[it.Name] {
			return fmt.Errorf("%s does not say what it said", it.Name)
		}
	}
	return nil
}
