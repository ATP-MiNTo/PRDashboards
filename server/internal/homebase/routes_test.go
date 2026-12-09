package homebase

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func ptr(s string) *string { return &s }

func TestValidate(t *testing.T) {
	many := make([]string, MaxRecipient+1)
	for i := range many {
		many[i] = fmt.Sprintf("app%d", i)
	}
	cases := []struct {
		name string
		r    Routes
		ok   bool
	}{
		{"default", DefaultRoutes(), true},
		{"main and custom", Routes{Main: ptr("illusion"), Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{"a", "b-c", "d.e"}}}}, true},
		{"absent app ids are fine", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{"gone"}}}}, true},
		{"off", Routes{Types: map[string]Route{TypeCIFailed: {Mode: ModeOff}}}, true},
		{"unknown type", Routes{Types: map[string]Route{"pr.closed": {Mode: ModeMain}}}, false},
		{"unknown mode", Routes{Types: map[string]Route{TypePRNew: {Mode: "all"}}}, false},
		{"empty mode", Routes{Types: map[string]Route{TypePRNew: {}}}, false},
		{"upper case id", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{"Illusion"}}}}, false},
		{"id with slash", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{"a/b"}}}}, false},
		{"id double dot", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{"a..b"}}}}, false},
		{"empty id", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{""}}}}, false},
		{"long id", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{strings.Repeat("a", 65)}}}}, false},
		{"64 chars id", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{strings.Repeat("a", 64)}}}}, true},
		{"duplicate", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{"a", "a"}}}}, false},
		{"too many", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: many}}}, false},
		{"32 ids", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: many[:MaxRecipient]}}}, true},
		{"bad main", Routes{Main: ptr("Not An Id")}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.r.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
			if err != nil && !errors.Is(err, ErrInvalidRoutes) {
				t.Fatalf("error does not wrap ErrInvalidRoutes: %v", err)
			}
		})
	}
}

func TestNormalizeFillsTheShape(t *testing.T) {
	got := Routes{Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{"a"}}}}.Normalize()
	if len(got.Types) != len(Types) {
		t.Fatalf("types = %v", got.Types)
	}
	if got.Types[TypePRMerged].Mode != ModeMain || got.Types[TypePRMerged].To == nil {
		t.Fatalf("missing type not defaulted: %+v", got.Types[TypePRMerged])
	}
	if got.Types[TypePRNew].Mode != ModeCustom || got.Main != nil {
		t.Fatalf("kept values lost: %+v", got)
	}
}

func TestRecipients(t *testing.T) {
	main := ptr("illusion")
	takes := []Receiver{{ID: "illusion", Accepts: []string{TypePRMerged}}}
	route := func(m Mode, to ...string) Routes {
		return Routes{Main: main, Types: map[string]Route{TypePRMerged: {Mode: m, To: to}, TypePRNew: {Mode: m, To: to}}}
	}
	cases := []struct {
		name      string
		r         Routes
		typ       string
		known     []Receiver
		haveKnown bool
		want      []string
	}{
		{"main, receivers unknown", route(ModeMain), TypePRNew, nil, false, []string{"illusion"}},
		{"main accepts", route(ModeMain), TypePRMerged, takes, true, []string{"illusion"}},
		{"main does not accept", route(ModeMain), TypePRNew, takes, true, nil},
		{"main not in the known list: the hub decides", route(ModeMain), TypePRNew, []Receiver{{ID: "other"}}, true, []string{"illusion"}},
		{"main unset", Routes{Types: map[string]Route{TypePRNew: {Mode: ModeMain}}}, TypePRNew, nil, false, nil},
		{"custom ignores main and the list", route(ModeCustom, "a", "b"), TypePRNew, takes, true, []string{"a", "b"}},
		{"custom dedupes", route(ModeCustom, "a", "b", "a"), TypePRNew, nil, false, []string{"a", "b"}},
		{"custom empty", route(ModeCustom), TypePRNew, nil, false, nil},
		{"off", route(ModeOff, "a"), TypePRNew, nil, false, nil},
		{"type without a route follows main", Routes{Main: main}, TypeCIFailed, nil, false, []string{"illusion"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Recipients(c.r, c.typ, c.known, c.haveKnown)
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("Recipients = %v, want %v", got, c.want)
			}
		})
	}
}

func TestCap(t *testing.T) {
	mk := func(typ string, n int) []Event {
		var out []Event
		for i := range n {
			out = append(out, Event{Type: typ, Title: fmt.Sprint(typ, i)})
		}
		return out
	}
	count := func(es []Event, typ string) int {
		n := 0
		for _, e := range es {
			if e.Type == typ {
				n++
			}
		}
		return n
	}
	got := Cap(append(mk(TypePRNew, 25), mk(TypeCIFailed, 3)...), 10)
	if count(got, TypePRNew) != 11 || count(got, TypeCIFailed) != 3 {
		t.Fatalf("counts: new=%d ci=%d", count(got, TypePRNew), count(got, TypeCIFailed))
	}
	last := got[len(got)-1]
	if last.Type != TypePRNew || last.Title != "and 15 more" || last.Data["more"] != 15 {
		t.Fatalf("summary = %+v", last)
	}
	if got := Cap(mk(TypePRNew, 10), 10); len(got) != 10 {
		t.Fatalf("exactly the cap must not add a summary, got %d", len(got))
	}
	if got := Cap(nil, 10); len(got) != 0 {
		t.Fatalf("nil in, %d out", len(got))
	}
}

func TestCleanTitleAndBody(t *testing.T) {
	if got := cleanTitle("a\nb\x00c\td", "x"); got != "a b c d" {
		t.Fatalf("title = %q", got)
	}
	if got := cleanTitle("  \n ", "Merge"); got != "Merge" {
		t.Fatalf("empty title = %q", got)
	}
	long := cleanTitle(strings.Repeat("é", 300), "x")
	if n := len([]rune(long)); n != MaxTitle || !strings.HasSuffix(long, "...") {
		t.Fatalf("long title has %d runes: %q", n, long[len(long)-5:])
	}
	if got := cleanBody("line1\nline2\t\x07end "); got != "line1\nline2\tend" {
		t.Fatalf("body = %q", got)
	}
	if n := len([]rune(cleanBody(strings.Repeat("a", 5000)))); n != MaxBody {
		t.Fatalf("body has %d runes", n)
	}
}

func TestParseEndpoint(t *testing.T) {
	const tok = "t0ken"
	cases := []struct {
		name, url, token string
		enabled, wantErr bool
		base, hostPort   string
	}{
		{"both empty is off", "", "", false, false, "", ""},
		{"no token", "http://127.0.0.1:4300/hub/v1", "", false, true, "", ""},
		{"no url", "", tok, false, true, "", ""},
		{"ok", "http://127.0.0.1:4300/hub/v1", tok, true, false, "http://127.0.0.1:4300/hub/v1", "127.0.0.1:4300"},
		{"trailing slash", "http://127.0.0.1:4300/hub/v1/", tok, true, false, "http://127.0.0.1:4300/hub/v1", "127.0.0.1:4300"},
		{"ipv6", "http://[::1]:4300/hub/v1", tok, true, false, "http://[::1]:4300/hub/v1", "[::1]:4300"},
		{"localhost", "http://localhost:4300/hub/v1", tok, true, false, "http://localhost:4300/hub/v1", "localhost:4300"},
		{"https", "https://127.0.0.1:4300/hub/v1", tok, false, true, "", ""},
		{"remote host", "http://example.com:4300/hub/v1", tok, false, true, "", ""},
		{"lan address", "http://192.168.1.5:4300/hub/v1", tok, false, true, "", ""},
		{"no port", "http://127.0.0.1/hub/v1", tok, false, true, "", ""},
		{"credentials", "http://u:p@127.0.0.1:4300/hub/v1", tok, false, true, "", ""},
		{"query", "http://127.0.0.1:4300/hub/v1?x=1", tok, false, true, "", ""},
		{"fragment", "http://127.0.0.1:4300/hub/v1#x", tok, false, true, "", ""},
		{"garbage", "://", tok, false, true, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ep, on, err := ParseEndpoint(c.url, c.token)
			if (err != nil) != c.wantErr || on != c.enabled {
				t.Fatalf("enabled=%v err=%v", on, err)
			}
			if err != nil && strings.Contains(err.Error(), tok) {
				t.Fatalf("error leaks the token: %v", err)
			}
			if ep.Base != c.base || ep.HostPort != c.hostPort {
				t.Fatalf("endpoint = %+v", ep)
			}
		})
	}
}

func TestBuilders(t *testing.T) {
	e := MergedEvent("PR_1", "o/r", 7, "Fix it", "dashboard", "squash")
	if e.Key != "pr.merged:PR_1" || e.Data["url"] != "https://github.com/o/r/pull/7" || e.Data["method"] != "squash" || e.Title != "o/r#7 merged: Fix it" {
		t.Fatalf("merged event = %+v", e)
	}
	if _, has := MergedEvent("PR_1", "o/r", 7, "t", "github", "").Data["method"]; has {
		t.Fatal("no method, no key")
	}
	m := MovedEvent("ABC-1", "Done", "rule", "by a status sync rule", "https://x.atlassian.net/browse/ABC-1", "")
	if m.Type != TypeTicketMoved || m.Title != "ABC-1 moved to Done" || m.Data["url"] == nil || m.Data["prId"] != nil {
		t.Fatalf("moved event = %+v", m)
	}
	if Label(TypeCIFailed) != "CI failed" || Label("x.y") != "x.y" {
		t.Fatal("labels")
	}
}
