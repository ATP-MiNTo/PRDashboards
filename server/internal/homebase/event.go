package homebase

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hub limits of a message.
const (
	MaxTitle = 200
	MaxBody  = 4000
	// MaxPerType is how many messages of one type one call sends one by one; the rest become one
	// summary, to stay inside the hub's rate limit (10 per second, burst 30).
	MaxPerType = 10
)

// Event is something that happened in this app, before it is routed. Key, when set, makes the
// event go out once: a second event with the same key is dropped.
type Event struct {
	Type     string
	Key      string
	Priority string
	Title    string
	Body     string
	Data     map[string]any
}

// Message is the body of POST /messages.
type Message struct {
	To       string         `json:"to"`
	Type     string         `json:"type"`
	Priority string         `json:"priority,omitempty"`
	Title    string         `json:"title"`
	Body     string         `json:"body,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
}

// cut shortens s to n characters, ending with "..." when it was cut.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-3]) + "..."
}

// cleanTitle removes control characters (a line break becomes a space), trims and cuts to the hub's
// limit. It is never empty.
func cleanTitle(s, fallback string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		s = fallback
	}
	return cut(s, MaxTitle)
}

// cleanBody keeps line breaks and tabs, drops other control characters and cuts to the hub's limit.
func cleanBody(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	return cut(strings.TrimSpace(s), MaxBody)
}

// Cap keeps at most limit events of each type, in order, and adds one summary event ("and N more")
// per type that had more, after the others. Types keep the order of their first event.
func Cap(events []Event, limit int) []Event {
	counts := map[string]int{}
	var order []string
	out := make([]Event, 0, len(events))
	for _, e := range events {
		if counts[e.Type] == 0 {
			order = append(order, e.Type)
		}
		counts[e.Type]++
		if counts[e.Type] <= limit {
			out = append(out, e)
		}
	}
	for _, t := range order {
		if extra := counts[t] - limit; extra > 0 {
			out = append(out, Event{
				Type:  t,
				Title: fmt.Sprintf("and %d more", extra),
				Body:  fmt.Sprintf("%d more %s messages were not sent one by one.", extra, Label(t)),
				Data:  map[string]any{"more": extra},
			})
		}
	}
	return out
}
