package eeinit

import (
	"strings"
	"unicode/utf8"
)

// maxLineLen is the longest line the draft may have: yamllint's and
// ansible-lint's default limit is 160.
const maxLineLen = 159

// wrapComments breaks comment text longer than limit characters at word
// boundaries. A comment line continues on lines with the same indentation and
// "# "; a comment after a list entry ("- pkg   # why") continues on comment
// lines below the entry. Lines of YAML (no comment) are left alone.
func wrapComments(text string, limit int) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if utf8.RuneCountInString(line) <= limit {
			out = append(out, line)
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		rest := line[len(indent):]
		var head, prefix, comment string
		switch {
		case strings.HasPrefix(rest, "# "):
			prefix, comment = indent+"# ", rest[2:]
		case strings.HasPrefix(rest, "- "):
			i := strings.Index(rest, "   # ")
			if i < 0 {
				out = append(out, line)
				continue
			}
			head = indent + rest[:i]
			prefix, comment = indent+"# ", rest[i+5:]
			// The entry keeps the first words of its comment if they fit.
			first := head + "   # "
			words := strings.Fields(comment)
			n := 0
			cur := first
			for n < len(words) {
				next := cur + words[n]
				if n > 0 {
					next = cur + " " + words[n]
				}
				if utf8.RuneCountInString(next) > limit {
					break
				}
				cur, n = next, n+1
			}
			if n == 0 {
				out = append(out, head)
			} else {
				out = append(out, cur)
			}
			out = append(out, wrapWords(prefix, strings.Join(words[n:], " "), limit)...)
			continue
		default:
			out = append(out, line)
			continue
		}
		out = append(out, wrapWords(prefix, comment, limit)...)
	}
	return strings.Join(out, "\n")
}

// wrapWords returns prefix+words as lines of at most limit characters (a
// single longer word stays whole).
func wrapWords(prefix, text string, limit int) []string {
	var lines []string
	cur := ""
	for _, w := range strings.Fields(text) {
		switch {
		case cur == "":
			cur = prefix + w
		case utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(w) > limit:
			lines = append(lines, cur)
			cur = prefix + w
		default:
			cur += " " + w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
