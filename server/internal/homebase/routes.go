package homebase

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// Message types this app sends, as the hub knows them.
const (
	TypePRMerged    = "pr.merged"
	TypeTicketMoved = "ticket.moved"
	TypePRNew       = "pr.new"
	TypeCIFailed    = "ci.failed"
)

// Types lists every message type in the order the settings show them.
var Types = []string{TypePRMerged, TypeTicketMoved, TypePRNew, TypeCIFailed}

var labels = map[string]string{
	TypePRMerged:    "Merge",
	TypeTicketMoved: "Ticket move",
	TypePRNew:       "New PR",
	TypeCIFailed:    "CI failed",
}

// Label is the name of a type in the UI and in summary messages.
func Label(t string) string {
	if l, ok := labels[t]; ok {
		return l
	}
	return t
}

// Mode says where the messages of one type go.
type Mode string

// Route modes.
const (
	ModeMain   Mode = "main"
	ModeCustom Mode = "custom"
	ModeOff    Mode = "off"
)

// Limits of a route.
const (
	MaxIDLen     = 64
	MaxRecipient = 32
)

var idPattern = regexp.MustCompile(`^[a-z0-9]+(?:[.-][a-z0-9]+)*$`)

// Route is where one type goes. To is kept when the mode changes, and only used in mode custom.
type Route struct {
	Mode Mode     `json:"mode"`
	To   []string `json:"to"`
}

// Routes is the stored notification setting: the main destination and a route for every type.
type Routes struct {
	Main  *string          `json:"main"`
	Types map[string]Route `json:"types"`
}

// DefaultRoutes is a fresh install: no main destination, every type follows it.
func DefaultRoutes() Routes {
	r := Routes{Types: make(map[string]Route, len(Types))}
	for _, t := range Types {
		r.Types[t] = Route{Mode: ModeMain, To: []string{}}
	}
	return r
}

// Normalize returns a copy with every known type present and no nil list, so a setting stored
// by an older version (or by hand) still has the whole shape.
func (r Routes) Normalize() Routes {
	out := DefaultRoutes()
	if r.Main != nil {
		m := *r.Main
		out.Main = &m
	}
	for _, t := range Types {
		if v, ok := r.Types[t]; ok {
			if v.Mode == "" {
				v.Mode = ModeMain
			}
			out.Types[t] = Route{Mode: v.Mode, To: append([]string{}, v.To...)}
		}
	}
	return out
}

// ErrInvalidRoutes wraps every validation failure.
var ErrInvalidRoutes = errors.New("invalid notification routes")

func validID(id string) bool { return len(id) <= MaxIDLen && idPattern.MatchString(id) }

// Validate checks the shape: known types only, a known mode, well formed unique ids and at most 32
// per type. It does not look at which apps exist: an app that is stopped or not approved yet keeps
// its place.
func (r Routes) Validate() error {
	if r.Main != nil && !validID(*r.Main) {
		return fmt.Errorf("%w: main is not an app id", ErrInvalidRoutes)
	}
	for t, v := range r.Types {
		if !slices.Contains(Types, t) {
			return fmt.Errorf("%w: unknown type %q", ErrInvalidRoutes, t)
		}
		switch v.Mode {
		case ModeMain, ModeCustom, ModeOff:
		default:
			return fmt.Errorf("%w: unknown mode for %s", ErrInvalidRoutes, t)
		}
		if len(v.To) > MaxRecipient {
			return fmt.Errorf("%w: at most %d apps for %s", ErrInvalidRoutes, MaxRecipient, t)
		}
		seen := make(map[string]struct{}, len(v.To))
		for _, id := range v.To {
			if !validID(id) {
				return fmt.Errorf("%w: %q is not an app id", ErrInvalidRoutes, id)
			}
			if _, dup := seen[id]; dup {
				return fmt.Errorf("%w: %s lists %s twice", ErrInvalidRoutes, t, id)
			}
			seen[id] = struct{}{}
		}
	}
	return nil
}

// Receiver is an app the hub says can take messages from this app.
type Receiver struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Accepts []string `json:"accepts"`
	Running bool     `json:"running"`
}

// Recipients resolves the app ids a message of type t goes to, without duplicates. Mode main uses
// the main destination, but skips it when the last known receivers list shows it and it does not
// accept t (the hub would refuse it). When the list is unknown, or does not show the app, the
// message goes out and the hub decides. Mode custom uses the chosen apps as they are.
func Recipients(r Routes, t string, known []Receiver, haveKnown bool) []string {
	route, ok := r.Types[t]
	if !ok {
		route = Route{Mode: ModeMain}
	}
	switch route.Mode {
	case ModeMain:
		if r.Main == nil {
			return nil
		}
		if haveKnown {
			for _, rc := range known {
				if rc.ID == *r.Main && !slices.Contains(rc.Accepts, t) {
					return nil
				}
			}
		}
		return []string{*r.Main}
	case ModeCustom:
		out := make([]string, 0, len(route.To))
		for _, id := range route.To {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return nil
}
