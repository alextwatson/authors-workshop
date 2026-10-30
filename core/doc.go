// Package core holds the pieces of Author's Workshop that both the Mac app and
// the iPhone app (via gomobile, see ../mobile) share: how chapter files are
// parsed, and how books are fetched from GitHub. Nothing here touches Wails, the
// keychain, or a file picker, so it builds for either platform.
package core

import (
	"sort"
	"strings"
)

// NormalizeFormat coerces a stored/incoming manuscript format to a known value,
// defaulting anything unrecognised (including "") to markdown.
func NormalizeFormat(format string) string {
	if format == "txt" {
		return "txt"
	}
	return "md"
}

// FormatForExt maps a manuscript file's extension back to its format.
func FormatForExt(ext string) string {
	if strings.EqualFold(ext, ".txt") {
		return "txt"
	}
	return "md"
}

// SplitDoc separates a chapter/scene file into its title and body, so the
// title can be edited and counted separately from the prose. In markdown the
// title is the first "# heading"; in plain text it's the first non-empty line.
func SplitDoc(content, format string) (title, body string) {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		isTxt := NormalizeFormat(format) == "txt"
		if !isTxt && !strings.HasPrefix(trimmed, "#") {
			break
		}
		if isTxt {
			// A txt title keeps a leading "#" — it's prose, not markdown.
			title = trimmed
		} else {
			title = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		}
		rest := lines[i+1:]
		// Drop only the single blank separator SerializeDoc writes, so blank
		// lines the writer keeps at the top of the body survive.
		if len(rest) > 0 && strings.TrimSpace(rest[0]) == "" {
			rest = rest[1:]
		}
		return title, strings.Join(rest, "\n")
	}
	return "", content
}

// SerializeDoc joins a title and body back into one file in the given format,
// mirroring the frontend's serializeDoc.
func SerializeDoc(title, body, format string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		return body
	}
	if NormalizeFormat(format) == "txt" {
		return t + "\n\n" + body
	}
	return "# " + t + "\n\n" + body
}

func CountWords(content string) int {
	return len(strings.Fields(content))
}

// SortByOrder sorts items into the user's order from manuscript/order.json:
// files listed there come first, in that order, then the rest alphabetically.
func SortByOrder[T any](items []T, filename func(T) string, order []string) {
	pos := make(map[string]int, len(order))
	for i, f := range order {
		pos[f] = i
	}
	sort.SliceStable(items, func(i, j int) bool {
		fi, fj := filename(items[i]), filename(items[j])
		pi, iOK := pos[fi]
		pj, jOK := pos[fj]
		if iOK && jOK {
			return pi < pj
		}
		if iOK != jOK {
			return iOK
		}
		return fi < fj
	})
}
