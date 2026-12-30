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

package uikit

// CopyPiece is a part of a tab that "y" can copy on its own: plain text, with
// none of the headlines or the path line the tab shows around it
// (design-docs/CopyToClipboard.md, "Pieces").
type CopyPiece struct {
	Label string
	Text  string
}

// SetCopyPieces says what "y" copies from the tab called name, in place of
// all of its text. SetTabs forgets them.
func (p *TabbedPane) SetCopyPieces(name string, pieces []CopyPiece) {
	if p.copies == nil {
		p.copies = map[string][]CopyPiece{}
	}
	p.copies[name] = pieces
}

// CopyPieces are the pieces of the active tab; none means "y" copies the
// tab's whole text.
func (p *TabbedPane) CopyPieces() []CopyPiece {
	return p.copies[p.ActiveName()]
}
