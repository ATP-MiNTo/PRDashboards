package update

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	good := map[string]Version{"0.0.0": {0, 0, 0}, "2.12.0": {2, 12, 0}, "10.20.30": {10, 20, 30}}
	for in, want := range good {
		got, err := ParseVersion(in)
		if err != nil || got != want || got.String() != in {
			t.Errorf("ParseVersion(%q) = %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "dev", "1", "1.2", "1.2.3.4", "v1.2.3", "1.2.3-rc1", "1.2.x", "01.2.3", "1..3", " 1.2.3", "-1.2.3", "1.2.3 ", "1234567890.0.0", "+1.2.3"} {
		if _, err := ParseVersion(in); err == nil {
			t.Errorf("ParseVersion(%q) accepted", in)
		}
	}
}

func TestCompare(t *testing.T) {
	v := func(s string) Version { x, _ := ParseVersion(s); return x }
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0}, {"1.0.1", "1.0.0", 1}, {"1.0.0", "1.0.1", -1}, {"1.2.0", "1.10.0", -1},
		{"2.0.0", "1.99.99", 1}, {"1.1.0", "1.0.9", 1}, {"0.9.9", "1.0.0", -1}, {"1.0.0", "1.1.0", -1}, {"1.0.0", "2.0.0", -1},
	}
	for _, c := range cases {
		if got := Compare(v(c.a), v(c.b)); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

const sample = `# Changelog

Intro text.

## [Unreleased]

### Added

- ignored

## [2.12.0] - 2026-12-17

### Added

- The desktop app, see [the doc](docs/features/updates.md) and ![img](x.png).
  It updates itself.
- Second ` + "`code`" + ` item.

### Fixed

- A fix
	continued with a tab.

## [2.11.0] - 2026-12-16

### Added

- Windows release.
    - nested item

* star bullet

## [2.10.0] - not-a-date

Loose text.

- Bullet without group

## [2.9.0]

### Changed

` + "```" + `
- inside a fence
## [9.9.9] - 2026-01-01
` + "```" + `

- after fence

## [2.8.0] - 2026-01-01

### Empty group
`

func TestEntries(t *testing.T) {
	got := Entries(sample, "2.9.0", "2.12.0")
	if len(got) != 3 {
		t.Fatalf("entries = %+v", got)
	}
	if got[0].Version != "2.12.0" || got[1].Version != "2.11.0" || got[2].Version != "2.10.0" {
		t.Fatalf("order = %v %v %v", got[0].Version, got[1].Version, got[2].Version)
	}
	want := Entry{Version: "2.12.0", Date: "2026-12-17", Groups: []Group{
		{Title: "Added", Items: []string{"The desktop app, see the doc and img. It updates itself.", "Second `code` item."}},
		{Title: "Fixed", Items: []string{"A fix continued with a tab."}},
	}}
	if !reflect.DeepEqual(got[0], want) {
		t.Fatalf("2.12.0 = %+v", got[0])
	}
	if g := got[1].Groups[0].Items; !reflect.DeepEqual(g, []string{"Windows release.", "nested item", "star bullet"}) {
		t.Fatalf("2.11.0 items = %q", g)
	}
	if got[2].Date != "" || got[2].Groups[0].Title != "" || got[2].Groups[0].Items[0] != "Bullet without group" {
		t.Fatalf("2.10.0 = %+v", got[2])
	}
}

func TestEntriesRange(t *testing.T) {
	if got := Entries(sample, "2.9.0", "2.11.0"); len(got) != 2 || got[0].Version != "2.11.0" {
		t.Fatalf("latest bound: %+v", got)
	}
	if got := Entries(sample, "2.12.0", "2.12.0"); got == nil || len(got) != 0 {
		t.Fatalf("nothing newer = %#v", got)
	}
	if got := Entries(sample, "dev", "2.12.0"); got == nil || len(got) != 0 {
		t.Fatalf("dev = %#v", got)
	}
	if got := Entries(sample, "2.0.0", "latest"); got == nil || len(got) != 0 {
		t.Fatalf("bad latest = %#v", got)
	}
	if got := Entries("", "1.0.0", "2.0.0"); got == nil || len(got) != 0 {
		t.Fatalf("empty notes = %#v", got)
	}
	// the section with an empty-group entry is kept without groups
	got := Entries(sample, "2.7.0", "2.8.0")
	if len(got) != 1 || got[0].Groups == nil || len(got[0].Groups) != 0 {
		t.Fatalf("empty group = %+v", got)
	}
}

func TestEntriesDuplicatesAndOrder(t *testing.T) {
	notes := "## [1.1.0] - 2026-01-02\n### A\n- one\n## [1.3.0] - 2026-01-04\n### A\n- three\n## [1.2.0] - 2026-01-03\n### A\n- two\n## [1.3.0] - 2026-01-04\n### A\n- dup\n## [bad]\n### A\n- x\n## 1.5.0\n- y\n"
	got := Entries(notes, "1.0.0", "2.0.0")
	if len(got) != 3 || got[0].Version != "1.3.0" || got[1].Version != "1.2.0" || got[2].Version != "1.1.0" || got[0].Groups[0].Items[0] != "three" {
		t.Fatalf("got %+v", got)
	}
}

func TestEntriesLimits(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 40; i++ {
		b.WriteString("## [1." + itoa(i) + ".0] - 2026-01-01\n### G\n- x\n")
	}
	got := Entries(b.String(), "1.0.0", "1.40.0")
	if len(got) != MaxEntries || got[0].Version != "1.40.0" || got[MaxEntries-1].Version != "1.11.0" {
		t.Fatalf("entries = %d, first %s", len(got), got[0].Version)
	}

	b.Reset()
	b.WriteString("## [1.1.0] - 2026-01-01\n")
	for g := 0; g < 10; g++ {
		b.WriteString("### Group " + itoa(g) + " " + strings.Repeat("t", 60) + "\n")
		for i := 0; i < 45; i++ {
			b.WriteString("- item " + itoa(i) + "\n")
		}
	}
	b.WriteString("### Long\n- " + strings.Repeat("é", 700) + "\n")
	e := Entries(b.String(), "1.0.0", "1.1.0")[0]
	if len(e.Groups) != MaxGroups {
		t.Fatalf("groups = %d", len(e.Groups))
	}
	if len(e.Groups[0].Items) != MaxItems || len([]rune(e.Groups[0].Title)) != MaxGroupRunes {
		t.Fatalf("items = %d, title = %d", len(e.Groups[0].Items), len([]rune(e.Groups[0].Title)))
	}

	b.Reset()
	b.WriteString("## [1.1.0] - 2026-01-01\n### Long\n- " + strings.Repeat("é", 700) + "\n")
	if l := len([]rune(Entries(b.String(), "1.0.0", "1.1.0")[0].Groups[0].Items[0])); l != MaxItemRunes {
		t.Fatalf("item runes = %d", l)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestCleanText(t *testing.T) {
	cases := map[string]string{
		"a\x00b\x1bc":                      "abc",
		"  many   spaces\t\there ":         "many spaces here",
		"[text](http://x.example/a(b)":     "text",
		"[a](u) and [b](v)":                "a and b",
		"`kept` as-is":                     "`kept` as-is",
		"bidi \u202eevil\u202c":            "bidi evil",
		"<b>html</b> stays text":           "<b>html</b> stays text",
		"nested [[x]](y)":                  "nested [[x]](y)",
		"line\r\nbreak":                    "line break",
		"zero\u200bwidth":                  "zerowidth",
		"[](empty)":                        "",
		"[link without url] and more text": "[link without url] and more text",
	}
	for in, want := range cases {
		if got := clean(in, 600); got != want {
			t.Errorf("clean(%q) = %q, want %q", in, got, want)
		}
	}
	if got := clean("ab cd", 3); got != "ab" {
		t.Errorf("cut = %q", got)
	}
}

func TestInvalidDate(t *testing.T) {
	if validDate("2026-13-45") != "" || validDate("") != "" || validDate("2026-12-17") != "2026-12-17" {
		t.Fatal("validDate")
	}
}
