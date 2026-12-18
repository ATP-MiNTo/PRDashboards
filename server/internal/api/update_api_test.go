package api_test

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/events"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/update"
)

type recShell struct {
	mu   sync.Mutex
	cmds []string
}

func (s *recShell) Send(c string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cmds = append(s.cmds, c)
	return nil
}

func (s *recShell) sent() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.cmds...)
}

type updRig struct {
	*rig
	l     login
	svc   *update.Service
	shell *recShell
	hub   *events.Hub
	busy  bool
}

const updNotes = "## [9.10.0] - 2026-12-20\n### Added\n- Ten\n  more text\n## [9.9.9] - 2026-12-17\n### Added\n- Current\n"

func newUpdRig(t *testing.T, supported, installable bool) *updRig {
	t.Helper()
	u := &updRig{shell: &recShell{}, hub: events.NewHub(events.Options{})}
	t.Cleanup(u.hub.Close)
	u.rig = newRig(t, webFS(), func(c *api.Config) {
		u.svc = update.New(update.Options{
			Supported: supported, Installable: installable, Current: "9.9.9",
			Shell: u.shell, Store: c.Store, Publisher: u.hub,
			Busy:  []func() bool{func() bool { return u.busy }},
			Clock: time.Now,
		})
		if err := u.svc.Load(t.Context()); err != nil {
			t.Fatal(err)
		}
		c.Updates = u.svc
		c.Events = u.hub
	})
	u.l = u.login()
	return u
}

func (u *updRig) state(w *httptest.ResponseRecorder) gen.UpdateState {
	u.t.Helper()
	var st gen.UpdateState
	if json.Unmarshal(w.Body.Bytes(), &st) != nil {
		u.t.Fatalf("%d %s", w.Code, w.Body)
	}
	return st
}

func TestUpdateGetWhenSupported(t *testing.T) {
	u := newUpdRig(t, true, true)
	w := u.do(http.MethodGet, "/api/update", "", cookie(u.l.cookie))
	st := u.state(w)
	if w.Code != http.StatusOK || !st.Supported || !st.Installable || st.State != "idle" || st.Current != "9.9.9" || st.Latest != nil || st.LastChecked != nil || st.Entries == nil || st.Paused {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `"entries":[]`) || !strings.Contains(w.Body.String(), `"latest":null`) {
		t.Fatalf("shape: %s", w.Body)
	}
}

func TestUpdateFlowCheckAvailableInstall(t *testing.T) {
	u := newUpdRig(t, true, true)
	w := u.do(http.MethodPost, "/api/update/check", "", u.l.write()...)
	if w.Code != http.StatusAccepted || u.state(w).State != "checking" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := u.shell.sent(); len(got) != 1 || got[0] != "check" {
		t.Fatalf("sent %v", got)
	}
	// a second click is a no-op
	if w := u.do(http.MethodPost, "/api/update/check", "", u.l.write()...); w.Code != http.StatusAccepted || len(u.shell.sent()) != 1 {
		t.Fatalf("%d %v", w.Code, u.shell.sent())
	}
	if err := u.svc.Apply(update.Input{State: "available", Version: "9.10.0", Notes: updNotes}); err != nil {
		t.Fatal(err)
	}
	w = u.do(http.MethodGet, "/api/update", "", cookie(u.l.cookie))
	st := u.state(w)
	if st.State != "available" || st.Latest == nil || *st.Latest != "9.10.0" || len(st.Entries) != 1 || st.Entries[0].Version != "9.10.0" ||
		st.Entries[0].Groups[0].Items[0] != "Ten more text" || st.LastChecked == nil {
		t.Fatalf("%s", w.Body)
	}
	w = u.do(http.MethodPost, "/api/update/install", "", u.l.write()...)
	if w.Code != http.StatusAccepted || u.state(w).State != "installing" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := u.shell.sent(); len(got) != 2 || got[1] != "install" {
		t.Fatalf("sent %v", got)
	}
}

func TestUpdateConflictCodes(t *testing.T) {
	u := newUpdRig(t, true, true)
	wantProblem(t, u.do(http.MethodPost, "/api/update/install", "", u.l.write()...), http.StatusConflict, "update_none")
	_ = u.svc.Apply(update.Input{State: "available", Version: "9.10.0", Notes: updNotes})
	u.busy = true
	wantProblem(t, u.do(http.MethodPost, "/api/update/install", "", u.l.write()...), http.StatusConflict, "update_busy")
	if len(u.shell.sent()) != 0 {
		t.Fatal("a busy install reached the shell")
	}
	u.busy = false
	if w := u.do(http.MethodPost, "/api/update/install", "", u.l.write()...); w.Code != http.StatusAccepted {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// a second install while one runs is busy
	wantProblem(t, u.do(http.MethodPost, "/api/update/install", "", u.l.write()...), http.StatusConflict, "update_busy")

	h := newUpdRig(t, true, false)
	_ = h.svc.Apply(update.Input{State: "available", Version: "9.10.0"})
	wantProblem(t, h.do(http.MethodPost, "/api/update/install", "", h.l.write()...), http.StatusConflict, "update_not_installable")
	if st := h.state(h.do(http.MethodGet, "/api/update", "", cookie(h.l.cookie))); st.Installable || st.State != "available" {
		t.Fatalf("%+v", st)
	}
}

func TestUpdateNotSupported(t *testing.T) {
	for name, g := range map[string]*updRig{"service off": newUpdRig(t, false, true)} {
		w := g.do(http.MethodGet, "/api/update", "", cookie(g.l.cookie))
		if st := g.state(w); w.Code != http.StatusOK || st.Supported || st.State != "idle" {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
		wantProblem(t, g.do(http.MethodPost, "/api/update/check", "", g.l.write()...), http.StatusConflict, "update_unsupported")
		wantProblem(t, g.do(http.MethodPost, "/api/update/install", "", g.l.write()...), http.StatusConflict, "update_unsupported")
		wantProblem(t, g.do(http.MethodPut, "/api/update/pause", `{"paused":true}`, g.l.write()...), http.StatusConflict, "update_unsupported")
		if len(g.shell.sent()) != 0 {
			t.Fatalf("%s: commands sent %v", name, g.shell.sent())
		}
	}
	// no service at all
	n := newSnapRig(t)
	w := n.do(http.MethodGet, "/api/update", "", cookie(n.l.cookie))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"supported":false`) || !strings.Contains(w.Body.String(), `"current":"9.9.9"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	wantProblem(t, n.do(http.MethodPost, "/api/update/check", "", n.l.write()...), http.StatusConflict, "update_unsupported")
	wantProblem(t, n.do(http.MethodPost, "/api/update/install", "", n.l.write()...), http.StatusConflict, "update_unsupported")
	wantProblem(t, n.do(http.MethodPut, "/api/update/pause", `{"paused":false}`, n.l.write()...), http.StatusConflict, "update_unsupported")
}

func TestUpdatePauseIsStoredAndValidated(t *testing.T) {
	u := newUpdRig(t, true, true)
	w := u.do(http.MethodPut, "/api/update/pause", `{"paused":true}`, u.l.write()...)
	if w.Code != http.StatusOK || !u.state(w).Paused {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if v, err := u.store.UpdatePausedVersion(t.Context()); err != nil || v != "9.9.9" {
		t.Fatalf("stored %q, %v", v, err)
	}
	// Check still works while paused
	if w := u.do(http.MethodPost, "/api/update/check", "", u.l.write()...); w.Code != http.StatusAccepted || !u.state(w).Paused {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	w = u.do(http.MethodPut, "/api/update/pause", `{"paused":false}`, u.l.write()...)
	if w.Code != http.StatusOK || u.state(w).Paused {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if v, _ := u.store.UpdatePausedVersion(t.Context()); v != "" {
		t.Fatalf("stored %q", v)
	}
	for name, body := range map[string]string{
		"missing":     `{}`,
		"not a bool":  `{"paused":"yes"}`,
		"extra field": `{"paused":true,"x":1}`,
		"array":       `[]`,
	} {
		if w := u.do(http.MethodPut, "/api/update/pause", body, u.l.write()...); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestUpdateRoutesPassTheWholeMiddlewareStack(t *testing.T) {
	u := newUpdRig(t, true, true)
	_ = u.svc.Apply(update.Input{State: "available", Version: "9.10.0"})
	type route struct{ method, path, body string }
	routes := []route{
		{http.MethodGet, "/api/update", ""},
		{http.MethodPost, "/api/update/check", ""},
		{http.MethodPost, "/api/update/install", ""},
		{http.MethodPut, "/api/update/pause", `{"paused":true}`},
	}
	for _, r := range routes {
		wantProblem(t, u.do(r.method, r.path, r.body), http.StatusUnauthorized, "unauthenticated")
		wantProblem(t, u.do(r.method, r.path, r.body, cookie(u.l.cookie), header("Sec-Fetch-Site", "cross-site")), http.StatusForbidden, "cross_site")
		wantProblem(t, u.do(r.method, r.path, r.body, cookie(u.l.cookie), withHost("evil.example")), http.StatusMisdirectedRequest, "misdirected_host")
		if r.method != http.MethodGet {
			wantProblem(t, u.do(r.method, r.path, r.body, cookie(u.l.cookie), header("Content-Type", "application/json")), http.StatusForbidden, "bad_csrf")
			wantProblem(t, u.do(r.method, r.path, r.body, append(u.l.write(), header("Origin", "http://evil.example"))...), http.StatusForbidden, "bad_origin")
		}
	}
	if got := u.shell.sent(); len(got) != 0 {
		t.Fatalf("a refused request reached the shell: %v", got)
	}
	if st := u.svc.Snapshot(); st.State != update.Available || st.Paused {
		t.Fatalf("a refused request changed the state: %+v", st)
	}
	// unknown update path is still a 404 problem
	wantProblem(t, u.do(http.MethodPost, "/api/update/other", "", u.l.write()...), http.StatusNotFound, "not_found")
}

// The update event carries the same JSON as GET /api/update.
func TestUpdateEventPayloadEqualsTheGetBody(t *testing.T) {
	u := newUpdRig(t, true, true)
	srv := httptest.NewServer(u.hub)
	defer srv.Close()
	_ = u.svc.Apply(update.Input{State: "available", Version: "9.10.0", Notes: updNotes})
	_, _ = u.svc.SetPaused(t.Context(), true)
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	var event, data string
	for sc.Scan() && data == "" {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "event: "); ok {
			event = v
		}
		if v, ok := strings.CutPrefix(line, "data: "); ok {
			data = v
		}
	}
	if event != events.Update {
		t.Fatalf("event %q", event)
	}
	w := u.do(http.MethodGet, "/api/update", "", cookie(u.l.cookie))
	var a, b any
	if json.Unmarshal([]byte(data), &a) != nil || json.Unmarshal(w.Body.Bytes(), &b) != nil {
		t.Fatalf("bad json %q %q", data, w.Body)
	}
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	if string(ab) != string(bb) {
		t.Fatalf("event %s\nGET   %s", ab, bb)
	}
}
