package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/homebase"
)

// hubToken is the secret of these tests. It is 43 base64url characters, like HomeBase's.
const hubToken = "k3J9xQ2mZpV8nLw0RtYb4HsD7cFgA1eUoIiX5MaNqPz"

type hubRig struct {
	*rig
	l     login
	hub   *httptest.Server
	calls atomic.Int32
	fail  atomic.Bool
}

// newHubRig starts a fake hub and an API whose notification service talks to it with hubToken.
func newHubRig(t *testing.T, enabled bool) *hubRig {
	t.Helper()
	r := &hubRig{}
	r.hub = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.calls.Add(1)
		if req.Header.Get("Authorization") != "Bearer "+hubToken || req.URL.Path != "/hub/v1/receivers" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		if r.fail.Load() {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"type":"x","title":"boom ` + hubToken + `","status":500,"code":"internal_error","detail":"secret hub detail ` + hubToken + `"}`))
			return
		}
		_, _ = w.Write([]byte(`{"receivers":[{"id":"illusion","name":"Project Illusion","accepts":["pr.merged","pr.new"],"running":true},{"id":"sleepy","name":"Sleepy","accepts":["ci.failed"],"running":false}]}`))
	}))
	t.Cleanup(r.hub.Close)
	g := newRig(t, webFS(), func(c *api.Config) {
		var hubAPI homebase.API
		if enabled {
			hubAPI = homebase.NewClient(r.hub.Client(), r.hub.URL+"/hub/v1", hubToken)
		}
		svc := homebase.New(homebase.Options{API: hubAPI, Store: c.Store, Log: c.Log})
		if err := svc.Load(t.Context()); err != nil {
			t.Fatal(err)
		}
		c.Notifications = svc
	})
	r.rig, r.l = g, g.login()
	return r
}

func routesBody(main string, mode string, to ...string) string {
	toJSON, _ := json.Marshal(to)
	if to == nil {
		toJSON = []byte("[]")
	}
	r := `{"mode":"` + mode + `","to":` + string(toJSON) + `}`
	m := "null"
	if main != "" {
		m = `"` + main + `"`
	}
	return `{"main":` + m + `,"types":{"pr.merged":` + r + `,"ticket.moved":{"mode":"off","to":[]},"pr.new":{"mode":"main","to":[]},"ci.failed":{"mode":"main","to":[]}}}`
}

func TestNotificationsDisabled(t *testing.T) {
	g := newHubRig(t, false)
	w := g.do(http.MethodGet, "/api/notifications", "", cookie(g.l.cookie))
	var st gen.NotificationsState
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &st) != nil || st.Enabled || st.Routes.Types.PrMerged.Mode != "main" || st.Routes.Main != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	wantProblem(t, g.do(http.MethodPut, "/api/notifications", routesBody("illusion", "main"), g.l.write()...), http.StatusConflict, "homebase_disabled")
	wantProblem(t, g.do(http.MethodGet, "/api/notifications/receivers", "", cookie(g.l.cookie)), http.StatusConflict, "homebase_disabled")
	if g.calls.Load() != 0 {
		t.Fatalf("a disabled app called the hub %d times", g.calls.Load())
	}
}

func TestNotificationsNilServiceIsDisabled(t *testing.T) {
	g := newSnapRig(t)
	w := g.do(http.MethodGet, "/api/notifications", "", cookie(g.l.cookie))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"enabled":false`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	wantProblem(t, g.do(http.MethodGet, "/api/notifications/receivers", "", cookie(g.l.cookie)), http.StatusConflict, "homebase_disabled")
	wantProblem(t, g.do(http.MethodPut, "/api/notifications", routesBody("", "main"), g.l.write()...), http.StatusConflict, "homebase_disabled")
}

func TestNotificationsRoutesRoundTrip(t *testing.T) {
	g := newHubRig(t, true)
	get := func() gen.NotificationsState {
		w := g.do(http.MethodGet, "/api/notifications", "", cookie(g.l.cookie))
		var st gen.NotificationsState
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &st) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return st
	}
	if st := get(); !st.Enabled || st.Routes.Main != nil || st.Routes.Types.CiFailed.Mode != "main" || st.Routes.Types.PrNew.To == nil {
		t.Fatalf("defaults = %+v", st)
	}
	// ids of apps that are not receivers are kept
	body := routesBody("gone-app", "custom", "illusion", "not-running.yet")
	w := g.do(http.MethodPut, "/api/notifications", body, g.l.write()...)
	var saved gen.NotificationRoutes
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &saved) != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if saved.Main == nil || *saved.Main != "gone-app" || saved.Types.PrMerged.Mode != "custom" || len(saved.Types.PrMerged.To) != 2 || saved.Types.TicketMoved.Mode != "off" {
		t.Fatalf("saved = %+v", saved)
	}
	if st := get(); st.Routes.Types.PrMerged.To[1] != "not-running.yet" || st.Routes.Main == nil {
		t.Fatalf("read back = %+v", st)
	}
	// stored under its own settings key, apart from the Settings
	raw, err := g.store.NotificationRoutes(t.Context())
	if err != nil || !strings.Contains(string(raw), `"gone-app"`) {
		t.Fatalf("stored %q, %v", raw, err)
	}
	if g.calls.Load() != 0 {
		t.Fatalf("saving routes called the hub %d times", g.calls.Load())
	}
}

func TestNotificationsPutValidation(t *testing.T) {
	g := newHubRig(t, true)
	put := func(body string) *httptest.ResponseRecorder {
		return g.do(http.MethodPut, "/api/notifications", body, g.l.write()...)
	}
	ok := routesBody("illusion", "main")
	many := make([]string, 33)
	for i := range many {
		many[i] = "app" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	bad := map[string]string{
		"unknown type":      strings.Replace(ok, `"ci.failed"`, `"ci.passed"`, 1),
		"extra type":        strings.Replace(ok, `"types":{`, `"types":{"pr.closed":{"mode":"main","to":[]},`, 1),
		"missing type":      strings.Replace(ok, `"ticket.moved":{"mode":"off","to":[]},`, "", 1),
		"unknown mode":      routesBody("illusion", "everyone"),
		"upper case id":     routesBody("Illusion", "main"),
		"id with a slash":   routesBody("a/b", "main"),
		"id too long":       routesBody(strings.Repeat("a", 65), "main"),
		"custom id invalid": routesBody("", "custom", "Bad_Id"),
		"empty id":          routesBody("", "custom", ""),
		"duplicate":         routesBody("", "custom", "a", "a"),
		"33 ids":            routesBody("", "custom", many...),
		"extra field":       strings.Replace(ok, `{"main"`, `{"token":"x","main"`, 1),
		"extra route field": strings.Replace(ok, `"mode":"main"`, `"mode":"main","x":1`, 1),
		"main is a number":  strings.Replace(ok, `"illusion"`, `5`, 1),
		"not an object":     `[]`,
	}
	for name, body := range bad {
		if w := put(body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, body %s", name, w.Code, w.Body)
		}
	}
	if w := put(routesBody("", "custom", many[:32]...)); w.Code != http.StatusOK {
		t.Fatalf("32 ids: %d %s", w.Code, w.Body)
	}
	if w := put(routesBody("a.b-c", "off")); w.Code != http.StatusOK {
		t.Fatalf("dotted id: %d %s", w.Code, w.Body)
	}
	// a null main is the way to clear it
	if w := put(routesBody("", "main")); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"main":null`) {
		t.Fatalf("clear main: %d %s", w.Code, w.Body)
	}
}

func TestNotificationsReceiversAreCachedAndHubFailuresAreNotLeaked(t *testing.T) {
	g := newHubRig(t, true)
	get := func() *httptest.ResponseRecorder {
		return g.do(http.MethodGet, "/api/notifications/receivers", "", cookie(g.l.cookie))
	}
	w := get()
	var out gen.NotificationReceivers
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Receivers) != 2 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if r := out.Receivers[0]; r.Id != "illusion" || r.Name != "Project Illusion" || !r.Running || len(r.Accepts) != 2 || out.Receivers[1].Running {
		t.Fatalf("receivers = %+v", out.Receivers)
	}
	get()
	get()
	if g.calls.Load() != 1 {
		t.Fatalf("three requests made %d hub calls, want 1 (30 s cache)", g.calls.Load())
	}

	// a hub that fails is a 502 with our own text, never the hub's
	f := newHubRig(t, true)
	f.fail.Store(true)
	w = f.do(http.MethodGet, "/api/notifications/receivers", "", cookie(f.l.cookie))
	wantProblem(t, w, http.StatusBadGateway, "homebase_unreachable")
	if strings.Contains(w.Body.String(), "secret hub detail") || strings.Contains(w.Body.String(), "boom") || strings.Contains(w.Body.String(), hubToken) {
		t.Fatalf("hub text leaked: %s", w.Body)
	}

	// a hub that is gone is a 502 as well
	f.hub.Close()
	f2 := newHubRig(t, true)
	f2.hub.Close()
	wantProblem(t, f2.do(http.MethodGet, "/api/notifications/receivers", "", cookie(f2.l.cookie)), http.StatusBadGateway, "homebase_unreachable")
}

func TestHubTokenNeverReachesAResponseOrALog(t *testing.T) {
	g := newHubRig(t, true)
	bodies := []string{}
	rec := func(w *httptest.ResponseRecorder) {
		bodies = append(bodies, w.Body.String())
		for k, v := range w.Header() {
			bodies = append(bodies, k+": "+strings.Join(v, ","))
		}
	}
	rec(g.do(http.MethodGet, "/api/notifications", "", cookie(g.l.cookie)))
	rec(g.do(http.MethodPut, "/api/notifications", routesBody("illusion", "main"), g.l.write()...))
	rec(g.do(http.MethodPut, "/api/notifications", `{"main":"Bad"}`, g.l.write()...))
	rec(g.do(http.MethodGet, "/api/notifications/receivers", "", cookie(g.l.cookie)))
	rec(g.do(http.MethodGet, "/api/settings", "", cookie(g.l.cookie)))
	g.hub.Close()
	g.calls.Store(0)
	g2 := newHubRig(t, true)
	g2.fail.Store(true)
	rec(g2.do(http.MethodGet, "/api/notifications/receivers", "", cookie(g2.l.cookie)))
	for _, b := range bodies {
		if strings.Contains(b, hubToken) {
			t.Fatalf("the hub token is in a response: %q", b)
		}
	}
	if strings.Contains(g.logs.String(), hubToken) || strings.Contains(g2.logs.String(), hubToken) {
		t.Fatal("the hub token is in the log")
	}
	raw, _ := g.store.NotificationRoutes(t.Context())
	if strings.Contains(string(raw), hubToken) {
		t.Fatal("the hub token is stored")
	}
}

func TestNotificationRoutesPassTheWholeMiddlewareStack(t *testing.T) {
	g := newHubRig(t, true)
	// no session
	wantProblem(t, g.do(http.MethodGet, "/api/notifications", ""), http.StatusUnauthorized, "unauthenticated")
	wantProblem(t, g.do(http.MethodGet, "/api/notifications/receivers", ""), http.StatusUnauthorized, "unauthenticated")
	wantProblem(t, g.do(http.MethodPut, "/api/notifications", routesBody("", "main")), http.StatusUnauthorized, "unauthenticated")
	// no CSRF token on a write
	wantProblem(t, g.do(http.MethodPut, "/api/notifications", routesBody("", "main"), cookie(g.l.cookie), header("Content-Type", "application/json")), http.StatusForbidden, "bad_csrf")
	// cross-site
	wantProblem(t, g.do(http.MethodGet, "/api/notifications/receivers", "", cookie(g.l.cookie), header("Sec-Fetch-Site", "cross-site")), http.StatusForbidden, "cross_site")
	// wrong host
	wantProblem(t, g.do(http.MethodGet, "/api/notifications", "", cookie(g.l.cookie), withHost("evil.example")), http.StatusMisdirectedRequest, "misdirected_host")
	if g.calls.Load() != 0 {
		t.Fatalf("a refused request reached the hub (%d calls)", g.calls.Load())
	}
}
