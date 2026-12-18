// Package update holds the in-app update state of the desktop app. The Tauri shell checks for and
// installs updates; this package owns the state the UI reads, the check schedule and the pause.
// It makes no outside calls: the shell does, and tells the app through a small command protocol.
//
// notes.go is pure: version parsing and the reading of CHANGELOG-format release notes.
package update

import (
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Limits of the parsed release notes.
const (
	MaxEntries       = 30
	MaxGroups        = 8
	MaxItems         = 40
	MaxItemRunes     = 600
	MaxGroupRunes    = 40
	maxVersionDigits = 9
)

// Entry is one released version in the notes.
type Entry struct {
	Version string  `json:"version"`
	Date    string  `json:"date"`
	Groups  []Group `json:"groups"`
}

// Group is one "### Title" section of an entry.
type Group struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

// Version is a strict x.y.z version.
type Version struct{ Major, Minor, Patch int }

// ErrBadVersion is returned by ParseVersion.
var ErrBadVersion = errors.New("not a version of the form x.y.z")

// ParseVersion reads "x.y.z": three numbers without sign, prefix, suffix, spaces or leading zeros.
func ParseVersion(s string) (Version, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, ErrBadVersion
	}
	var n [3]int
	for i, p := range parts {
		if p == "" || len(p) > maxVersionDigits || (len(p) > 1 && p[0] == '0') {
			return Version{}, ErrBadVersion
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return Version{}, ErrBadVersion
			}
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, ErrBadVersion
		}
		n[i] = v
	}
	return Version{n[0], n[1], n[2]}, nil
}

// String returns "x.y.z".
func (v Version) String() string {
	return strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
}

// Compare returns -1, 0 or 1 as a is older than, equal to or newer than b.
func Compare(a, b Version) int {
	for _, d := range [3]int{a.Major - b.Major, a.Minor - b.Minor, a.Patch - b.Patch} {
		switch {
		case d < 0:
			return -1
		case d > 0:
			return 1
		}
	}
	return 0
}

var (
	headingRe = regexp.MustCompile(`^##\s+\[([^\]]*)\](?:\s+-\s+(\S+))?\s*$`)
	linkRe    = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	bulletRe  = regexp.MustCompile(`^\s*[-*]\s+(.*)$`)
)

// Entries returns the entries of notes (CHANGELOG format) with current < version <= latest, newest
// first. When current or latest is not a valid version, or nothing is newer than current, the
// list is empty (never nil).
func Entries(notes, current, latest string) []Entry {
	out := []Entry{}
	cur, err := ParseVersion(current)
	if err != nil {
		return out
	}
	top, err := ParseVersion(latest)
	if err != nil {
		return out
	}
	type found struct {
		v Version
		e Entry
	}
	var all []found
	seen := map[Version]bool{}
	for _, raw := range parseNotes(notes) {
		v, err := ParseVersion(raw.Version)
		if err != nil || Compare(v, cur) <= 0 || Compare(v, top) > 0 || seen[v] {
			continue
		}
		seen[v] = true
		all = append(all, found{v, raw})
	}
	sort.SliceStable(all, func(i, j int) bool { return Compare(all[i].v, all[j].v) > 0 })
	for _, f := range all {
		if len(out) == MaxEntries {
			break
		}
		out = append(out, f.e)
	}
	return out
}

// parseNotes reads every "## [version]" section, in file order, with the limits applied.
func parseNotes(notes string) []Entry {
	var (
		entries []Entry
		entry   *Entry
		group   *Group
		item    *strings.Builder
		fenced  bool
	)
	flushItem := func() {
		if item == nil {
			return
		}
		text := clean(item.String(), MaxItemRunes)
		item = nil
		if text == "" || group == nil || len(group.Items) >= MaxItems {
			return
		}
		group.Items = append(group.Items, text)
	}
	flushGroup := func() {
		flushItem()
		if group != nil && len(group.Items) > 0 && entry != nil && len(entry.Groups) < MaxGroups {
			entry.Groups = append(entry.Groups, *group)
		}
		group = nil
	}
	flushEntry := func() {
		flushGroup()
		if entry != nil {
			entries = append(entries, *entry)
		}
		entry = nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(notes, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		switch {
		case strings.HasPrefix(line, "## "):
			flushEntry()
			if m := headingRe.FindStringSubmatch(line); m != nil {
				entry = &Entry{Version: strings.TrimSpace(m[1]), Date: validDate(m[2]), Groups: []Group{}}
			}
		case entry == nil:
		case strings.HasPrefix(line, "### "):
			flushGroup()
			group = &Group{Title: clean(line[4:], MaxGroupRunes), Items: []string{}}
		case strings.TrimSpace(line) == "":
			flushItem()
		default:
			if m := bulletRe.FindStringSubmatch(line); m != nil {
				flushItem()
				if group == nil {
					group = &Group{Items: []string{}}
				}
				item = &strings.Builder{}
				item.WriteString(m[1])
			} else if item != nil && (line[0] == ' ' || line[0] == '\t') {
				item.WriteString(" ")
				item.WriteString(line)
			} else {
				flushItem()
			}
		}
	}
	flushEntry()
	return entries
}

func validDate(s string) string {
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return ""
	}
	return s
}

// clean turns markdown text into plain one-line text: links reduced to their text, control and
// format characters removed, whitespace collapsed, cut to max runes.
func clean(s string, limit int) string {
	s = linkRe.ReplaceAllString(s, "$1")
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	return truncateRunes(s, limit)
}

func truncateRunes(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return strings.TrimSpace(string(r[:limit]))
	}
	return s
}
