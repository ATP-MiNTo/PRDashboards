package api_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api"
)

const openHubToken = "k3J9xQ2mZpV8nLw0RtYb4HsD7cFgA1eUoIiX5MaNqPz"

var openPath = regexp.MustCompile(`^/auth/launch#t=([A-Za-z0-9_-]+)$`)

func sign(token string, ts int64, body string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte(strconv.FormatInt(ts, 10) + "." + body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func openRig(t *testing.T) *rig {
	t.Helper()
	return newRig(t, webFS(), func(c *api.Config) { c.HomeBaseToken = openHubToken })
}

// open sends the request HomeBase sends; opts adjust it afterwards.
func (g *rig) open(body string, opts ...reqOpt) *httptest.ResponseRecorder {
	g.t.Helper()
	ts := g.clock.Now().Unix()
	all := append([]reqOpt{
		header("Content-Type", "application/json"),
		header("X-HomeBase-Timestamp", strconv.FormatInt(ts, 10)),
		header("X-HomeBase-Signature", sign(openHubToken, ts, body)),
		noHeader("Origin"),
		noHeader("Sec-Fetch-Site"),
	}, opts...)
	return g.do(http.MethodPost, "/homebase/open", body, all...)
}

func (g *rig) openAt(body string, ts int64) *httptest.ResponseRecorder {
	g.t.Helper()
	return g.open(body,
		header("X-HomeBase-Timestamp", strconv.FormatInt(ts, 10)),
		header("X-HomeBase-Signature", sign(openHubToken, ts, body)))
}

func TestHomeBaseOpenIssuesOneUseLink(t *testing.T) {
	g := openRig(t)
	w := g.open("{}")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("headers %v", w.Header())
	}
	var out struct{ Path string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	m := openPath.FindStringSubmatch(out.Path)
	if m == nil {
		t.Fatalf("path %q", out.Path)
	}
	if w := g.do(http.MethodPost, "/api/session", tokenBody(m[1])); w.Code != http.StatusNoContent {
		t.Fatalf("the issued token did not sign in: %d", w.Code)
	}
	wantProblem(t, g.do(http.MethodPost, "/api/session", tokenBody(m[1])), http.StatusUnauthorized, "invalid_launch_token")
	if strings.Contains(g.logs.String(), m[1]) || strings.Contains(g.logs.String(), openHubToken) {
		t.Fatalf("secret in logs: %s", g.logs)
	}
	if !strings.Contains(g.logs.String(), `"path":"/homebase/open"`) {
		t.Fatalf("no access line: %s", g.logs)
	}
}

func TestHomeBaseOpenKeepsTheStartScriptToken(t *testing.T) {
	g := openRig(t)
	cur := g.launcher.Current()
	for range 3 {
		if w := g.open("{}"); w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
	}
	if g.launcher.Current() != cur {
		t.Fatal("issuing changed the token of the launch file")
	}
	if w := g.do(http.MethodPost, "/api/session", tokenBody(cur)); w.Code != http.StatusNoContent {
		t.Fatalf("start script token refused: %d", w.Code)
	}
}

func TestHomeBaseOpenRefusals(t *testing.T) {
	g := openRig(t)
	now := g.clock.Now().Unix()
	wantProblem(t, g.open("{}", header("X-HomeBase-Signature", sign("another-token-another-token-another-token", now, "{}"))), 401, "homebase_unauthenticated")
	wantProblem(t, g.open("{}", header("X-HomeBase-Signature", strings.TrimPrefix(sign(openHubToken, now, "{}"), "sha256="))), 401, "homebase_unauthenticated")
	wantProblem(t, g.open("{}", header("X-HomeBase-Signature", "sha256=zz")), 401, "homebase_unauthenticated")
	wantProblem(t, g.open("{}", noHeader("X-HomeBase-Signature")), 401, "homebase_unauthenticated")
	wantProblem(t, g.open("{}", noHeader("X-HomeBase-Timestamp")), 401, "homebase_unauthenticated")
	wantProblem(t, g.open("{}", header("X-HomeBase-Timestamp", "abc")), 401, "homebase_unauthenticated")
	// a signature for another body
	wantProblem(t, g.open(`{"a":1}`, header("X-HomeBase-Signature", sign(openHubToken, now, "{}"))), 401, "homebase_unauthenticated")
	wantProblem(t, g.openAt("{}", now-int64(5*time.Minute/time.Second)-1), 401, "homebase_unauthenticated")
	wantProblem(t, g.openAt("{}", now+int64(5*time.Minute/time.Second)+1), 401, "homebase_unauthenticated")
	if w := g.openAt("{}", now-int64(5*time.Minute/time.Second)); w.Code != http.StatusOK {
		t.Fatalf("edge of the window refused: %d", w.Code)
	}
	if w := g.openAt("{}", now+60); w.Code != http.StatusOK {
		t.Fatalf("slightly early refused: %d", w.Code)
	}
}

func TestHomeBaseOpenIsNotABrowserEndpoint(t *testing.T) {
	g := openRig(t)
	wantProblem(t, g.open("{}", header("Origin", origin)), 403, "not_a_browser_endpoint")
	wantProblem(t, g.open("{}", header("Origin", "null")), 403, "not_a_browser_endpoint")
	for _, site := range []string{"same-origin", "same-site", "cross-site", "none"} {
		wantProblem(t, g.open("{}", header("Sec-Fetch-Site", site)), 403, "not_a_browser_endpoint")
	}
	wantProblem(t, g.open("{}", withHost("evil.example:4317")), 421, "misdirected_host")
	wantProblem(t, g.open("{}", withHost("127.0.0.1:9999")), 421, "misdirected_host")
}

func TestHomeBaseOpenShape(t *testing.T) {
	g := openRig(t)
	for _, m := range []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodHead} {
		w := g.do(m, "/homebase/open", "")
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
			t.Errorf("%s: %d %q", m, w.Code, w.Header().Get("Allow"))
		}
	}
	if w := g.do(http.MethodOptions, "/homebase/open", ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("OPTIONS: %d", w.Code)
	}
	wantProblem(t, g.open("{}", header("Content-Type", "text/plain")), 415, "unsupported_media_type")
	wantProblem(t, g.open("{}", noHeader("Content-Type")), 415, "unsupported_media_type")
	if w := g.open("{}", header("Content-Type", "application/json; charset=utf-8")); w.Code != http.StatusOK {
		t.Errorf("charset: %d", w.Code)
	}
	for _, body := range []string{`[]`, `"x"`, `5`, `null`, `true`, `{`, ``} {
		wantProblem(t, g.open(body), 400, "invalid_body")
	}
	wantProblem(t, g.open(`{"pad":"`+strings.Repeat("a", 1100)+`"}`), 413, "body_too_large")
	if w := g.open(`{"extra":1}`); w.Code != http.StatusOK {
		t.Errorf("object with fields: %d", w.Code)
	}
}

func TestHomeBaseOpenRateLimit(t *testing.T) {
	g := openRig(t)
	for i := range 5 {
		if w := g.open("{}"); w.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i, w.Code)
		}
	}
	w := g.open("{}")
	wantProblem(t, w, 429, "rate_limited")
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	// an unsigned request does not spend the budget
	g.clock.Advance(13 * time.Second)
	wantProblem(t, g.open("{}", noHeader("X-HomeBase-Signature")), 401, "homebase_unauthenticated")
	if w := g.open("{}"); w.Code != http.StatusOK {
		t.Fatalf("after refill: %d", w.Code)
	}
}

func TestHomeBaseOpenAbsentWithoutHub(t *testing.T) {
	g := newRig(t, webFS())
	for _, m := range []string{http.MethodPost, http.MethodGet} {
		opts := []reqOpt{header("Content-Type", "application/json"), noHeader("Origin"), noHeader("Sec-Fetch-Site")}
		got := g.do(m, "/homebase/open", "{}", opts...)
		want := g.do(m, "/homebase/unknown", "{}", opts...)
		if got.Code != want.Code || got.Body.String() != want.Body.String() {
			t.Errorf("%s: %d %q differs from an unknown path: %d %q", m, got.Code, got.Body, want.Code, want.Body)
		}
	}
	if w := g.do(http.MethodGet, "/homebase/open", ""); w.Code != http.StatusNotFound {
		t.Errorf("GET: %d, want 404", w.Code)
	}
}

func TestHomeBaseTokenNeverEchoed(t *testing.T) {
	g := openRig(t)
	var all []*httptest.ResponseRecorder
	now := g.clock.Now().Unix()
	all = append(all,
		g.open("{}"),
		g.open("{}", noHeader("X-HomeBase-Signature")),
		g.openAt("{}", now-3600),
		g.open("[]"),
		g.open("{}", header("Origin", origin)),
	)
	for _, w := range all {
		if strings.Contains(w.Body.String(), openHubToken) || strings.Contains(w.Body.String(), "sha256=") {
			t.Fatalf("secret in response: %s", w.Body)
		}
		for k, v := range w.Header() {
			if strings.Contains(strings.Join(v, ","), openHubToken) {
				t.Fatalf("secret in header %s", k)
			}
		}
	}
	if strings.Contains(g.logs.String(), openHubToken) || strings.Contains(g.logs.String(), "sha256=") {
		t.Fatalf("secret in logs: %s", g.logs)
	}
}
