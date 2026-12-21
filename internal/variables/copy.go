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

package variables

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/uikit"
	"code.aw.net/claude/tangsible/internal/varscrawl"
	"code.aw.net/claude/tangsible/internal/vaultcrypto"
)

// The pure half of "y" (design-docs/Variables.md, "Copy"): the text the value
// or the definition of one definition copies. Nothing here touches tview.

// errWholeFileVault: the definition's file is encrypted as a whole with
// ansible-vault, so there is neither a source to copy nor a value to read.
var errWholeFileVault = errors.New("the file is encrypted with ansible-vault as a whole - open it with e or tangsible vault")

// errNoSource: a vaulted value needs its source text to be decrypted.
var errNoSource = errors.New("the definition's source was not found in its file (changed since it was read? R reads again)")

// maskedPrefix starts the text the crawl shows for a value it masked
// (varscrawl: "<vaulted>").
const maskedPrefix = "<vaulted"

// definitionSource is the verbatim source lines of d - the same range the file
// page marks: the key's line and the more indented lines (and list items)
// of its value, ending in a newline. ok is false when d has no such lines:
// no file, no line, or the line is not the top-level `name:` of a YAML
// mapping (an INI inventory, a YAML inventory's nested vars, a file edited
// since it was read). A file encrypted as a whole is errWholeFileVault.
func definitionSource(name string, d varscrawl.Definition) (text string, ok bool, err error) {
	if d.Path == "" || d.Line < 1 {
		return "", false, nil
	}
	data, err := os.ReadFile(d.Path)
	if err != nil || len(data) > uikit.MaxFileBytes {
		return "", false, nil
	}
	if uikit.IsVaultContent(data) {
		return "", false, errWholeFileVault
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	k := keyStart(lines, name, d.Line)
	if k < 0 {
		return "", false, nil
	}
	start, end := definitionSpan(lines, k+1)
	return strings.Join(lines[start:end+1], "\n") + "\n", true, nil
}

// keyLine matches a line that starts the top-level key name.
func keyLine(name string) *regexp.Regexp {
	q := regexp.QuoteMeta(name)
	return regexp.MustCompile(`^(?:` + q + `|"` + q + `"|'` + q + `')[ \t]*:(?:[ \t]|$)`)
}

// definitionText is what "copy the definition" copies: always YAML source,
// nothing else. The verbatim source lines when the definition has them
// (so a vaulted value stays encrypted, as in the file), else `name: value`
// built from the value the crawl read. rebuilt says the definition was
// expected to be in a file line but that line is gone - the file changed
// after it was read - so the text is rebuilt, not the file's own.
func definitionText(name string, d varscrawl.Definition) (text string, rebuilt bool, err error) {
	src, ok, err := definitionSource(name, d)
	if err != nil {
		return "", false, err
	}
	if ok {
		return src, false, nil
	}
	n, err := jsonNode(d.Value)
	if err != nil {
		return "", false, err
	}
	out, err := marshalNode(&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, n,
	}})
	if err != nil {
		return "", false, err
	}
	rebuilt = d.Path != "" && d.Line > 0 && !strings.HasPrefix(d.Level, "inventory file")
	return out, rebuilt, nil
}

// copyPreviews are one line each of what the two choices of the copy dialog
// would copy: the value as the list shows it, and the first line of the
// definition. They only read; nothing is decrypted.
func copyPreviews(name string, d varscrawl.Definition) (value, definition string) {
	value = valueSummary(d.Value)
	if strings.HasPrefix(value, maskedPrefix) {
		value = "(vaulted, copied decrypted)"
	}
	text, _, err := definitionText(name, d)
	if err != nil {
		return value, "(" + err.Error() + ")"
	}
	first, rest, more := strings.Cut(strings.TrimRight(text, "\n"), "\n")
	if more && strings.TrimSpace(rest) != "" {
		first += " …"
	}
	return value, first
}

// valueText is what "copy the value" copies: the full value, not the one-line
// display form. A string is copied as it is, anything else as YAML. A vaulted
// value is decrypted with the passwords secrets returns (called only when a
// value is vaulted), also one nested in a dict or list; decrypted says so.
func valueText(name string, d varscrawl.Definition, secrets func() ([]vaultcrypto.Secret, error)) (text string, decrypted bool, err error) {
	n, err := jsonNode(d.Value)
	if err != nil {
		return "", false, err
	}
	if !hasMasked(n) {
		text, err = renderValue(n)
		return text, false, err
	}
	// Vaulted: the crawl only has the masked text, the real one is in the file.
	src, ok, err := definitionSource(name, d)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, errNoSource
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil || len(doc.Content) == 0 ||
		doc.Content[0].Kind != yaml.MappingNode || len(doc.Content[0].Content) < 2 {
		return "", false, errNoSource
	}
	val := doc.Content[0].Content[1]
	var ss []vaultcrypto.Secret
	if err := decryptNodes(val, func() ([]vaultcrypto.Secret, error) {
		if ss == nil {
			s, err := secrets()
			if err != nil {
				return nil, err
			}
			ss = s
		}
		return ss, nil
	}); err != nil {
		return "", false, err
	}
	text, err = renderValue(val)
	return text, true, err
}

// decryptNodes replaces every !vault scalar below n with its plaintext
// string.
func decryptNodes(n *yaml.Node, secrets func() ([]vaultcrypto.Secret, error)) error {
	if n.Kind == yaml.ScalarNode && n.Tag == "!vault" {
		ss, err := secrets()
		if err != nil {
			return err
		}
		plain, _, err := vaultcrypto.DecryptWith(n.Value, ss)
		switch {
		case errors.Is(err, vaultcrypto.ErrHMACMismatch):
			label, _ := vaultcrypto.Label(n.Value)
			if label == "" {
				return errors.New("no vault password opens the value")
			}
			return fmt.Errorf("no vault password opens the value (vault id %q)", label)
		case err != nil:
			return err
		}
		n.Tag, n.Value, n.Style = "!!str", plain, 0
		return nil
	}
	for _, c := range n.Content {
		if err := decryptNodes(c, secrets); err != nil {
			return err
		}
	}
	return nil
}

// jsonNode reads raw (the crawl's JSON, which is YAML too) as a yaml node,
// keeping the order of keys.
func jsonNode(raw []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("the value could not be read: %w", err)
	}
	if len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
	}
	return doc.Content[0], nil
}

// hasMasked reports whether n holds a value the crawl masked.
func hasMasked(n *yaml.Node) bool {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" && strings.HasPrefix(n.Value, maskedPrefix) {
		return true
	}
	for _, c := range n.Content {
		if hasMasked(c) {
			return true
		}
	}
	return false
}

// renderValue is a value as text: a string as it is, anything else as YAML.
func renderValue(n *yaml.Node) (string, error) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" {
		return n.Value, nil
	}
	out, err := marshalNode(n)
	if err != nil {
		return "", err
	}
	if n.Kind == yaml.ScalarNode {
		out = strings.TrimRight(out, "\n")
	}
	return out, nil
}

// marshalNode is n as block-style YAML (the JSON it came from is flow style).
func marshalNode(n *yaml.Node) (string, error) {
	clearStyle(n)
	out, err := yaml.Marshal(n)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// yaml11Bool matches the words YAML 1.1 reads as booleans: yaml.v3 (1.2) leaves
// them unquoted, ansible's parser does not read them as strings.
var yaml11Bool = regexp.MustCompile(`^(?i:y|n|yes|no|on|off|true|false)$`)

func clearStyle(n *yaml.Node) {
	n.Style &^= yaml.FlowStyle | yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" && yaml11Bool.MatchString(n.Value) {
		n.Style = yaml.DoubleQuotedStyle // ansible's PyYAML (YAML 1.1) would read it as a boolean
	}
	for _, c := range n.Content {
		clearStyle(c)
	}
}
