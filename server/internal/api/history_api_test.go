package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/auth"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

func TestGetHistoryReturnsRowsWithTicketsAndRetryIDs(t *testing.T) {
	g := newSnapRig(t)
	at := g.clock.Now().Add(-time.Hour)
	st := "Done"
	err := g.store.RecordMerge(context.Background(), store.Merged{
		Now: at, PRID: "PR_1", Key: "k",
		Retries: []store.RetryRow{{PRID: "PR_1", TicketKey: "INP-2", TransitionID: "31", ToStatus: "Done", LastError: "x"}},
		History: &store.HistoryRow{
			PRID: "PR_1", Repo: "acme/web", Number: 4, Title: "Fix INP-1", MergedAt: at.Unix(), Roles: []string{"assigned"}, Source: "dashboard",
			Tickets: []store.HistoryTicket{{Key: "INP-1", Status: &st, Outcome: "moved"}, {Key: "INP-2", Outcome: "failed"}},
		},
		Encode: func(map[string]int64) ([]byte, error) { return []byte(`{}`), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	url := "/api/history?from=" + strconv.FormatInt(at.Add(-time.Hour).Unix(), 10) + "&to=" + strconv.FormatInt(at.Add(time.Hour).Unix(), 10)
	w := g.do(http.MethodGet, url, "", cookie(g.l.cookie))
	var page gen.HistoryPage
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Truncated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	it := page.Items[0]
	if it.PrId != "PR_1" || it.Author != nil || it.Additions != nil || it.Source != "dashboard" || len(it.Tickets) != 2 ||
		it.Tickets[0].RetryId != nil || it.Tickets[1].RetryId == nil || it.Tickets[1].Status != nil || !it.MergedAt.Equal(at) {
		t.Fatalf("%+v", it)
	}
	if !strings.Contains(w.Body.String(), `"author":null`) {
		t.Fatalf("%s", w.Body)
	}
	if triggers, relinks, _ := g.p.counts(); triggers+relinks != 0 {
		t.Fatal("reading history made the poller work")
	}
}

func TestGetHistoryValidatesTheRange(t *testing.T) {
	g := newSnapRig(t)
	get := func(q string) int {
		return g.do(http.MethodGet, "/api/history"+q, "", cookie(g.l.cookie)).Code
	}
	tenYears := strconv.FormatInt(11*366*24*3600, 10)
	for q, want := range map[string]int{
		"": 400, "?from=1": 400, "?from=a&to=2": 400, "?from=-1&to=5": 400,
		"?from=5&to=5": 422, "?from=9&to=5": 422, "?from=0&to=" + tenYears: 422,
		"?from=5&to=6": 200, "?from=0&to=" + strconv.FormatInt(10*365*24*3600, 10): 200,
	} {
		if got := get(q); got != want {
			t.Errorf("%q: %d, want %d", q, got, want)
		}
	}
	wantProblem(t, g.do(http.MethodGet, "/api/history?from=1&to=2", ""), http.StatusUnauthorized, "unauthenticated")
}

func TestStartHistoryImport(t *testing.T) {
	g := newSnapRig(t)
	post := func(body string) (int, gen.HistoryImport, string) {
		w := g.do(http.MethodPost, "/api/history/import", body, g.l.write()...)
		var st gen.HistoryImport
		_ = json.Unmarshal(w.Body.Bytes(), &st)
		return w.Code, st, w.Body.String()
	}
	today := g.clock.Now().UTC().Truncate(24 * time.Hour)
	if code, st, body := post(""); code != http.StatusAccepted || st.State != "running" {
		t.Fatalf("%d %s", code, body)
	}
	if got := g.p.started[0]; !got.Equal(today.AddDate(0, 0, -365)) {
		t.Fatalf("default since %v", got)
	}
	// A second call while it runs starts nothing.
	if code, st, _ := post(`{"since":"2026-01-01"}`); code != http.StatusAccepted || st.State != "running" || len(g.p.started) != 1 {
		t.Fatalf("%d %+v %d", code, st, len(g.p.started))
	}
	g.p.imp = gen.HistoryImport{State: "done"}
	since := today.AddDate(0, -3, 0).Format("2006-01-02")
	if code, _, body := post(`{"since":"` + since + `"}`); code != http.StatusAccepted || len(g.p.started) != 2 || g.p.started[1].Format("2006-01-02") != since {
		t.Fatalf("%d %s %v", code, body, g.p.started)
	}
	for _, body := range []string{
		`{"since":"` + today.AddDate(0, 0, 1).Format("2006-01-02") + `"}`,
		`{"since":"` + today.AddDate(-5, 0, -1).Format("2006-01-02") + `"}`,
	} {
		if code, _, b := post(body); code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, code, b)
		}
	}
	for _, body := range []string{`{"since":"yesterday"}`, `{"since":"2026-01-01","x":1}`, `{"since":5}`} {
		if code, _, _ := post(body); code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
	if len(g.p.started) != 2 {
		t.Fatalf("a refused request started a job: %d", len(g.p.started))
	}
	wantProblem(t, g.do(http.MethodPost, "/api/history/import", "", cookie(g.l.cookie)), http.StatusForbidden, "bad_csrf")
}

func TestStartHistoryImportNeedsGitHub(t *testing.T) {
	g := newSnapRig(t)
	g.a.tokenErr = auth.ErrNotConnected
	wantProblem(t, g.do(http.MethodPost, "/api/history/import", "", g.l.write()...), http.StatusConflict, "not_connected")
	if len(g.p.started) != 0 {
		t.Fatal("started without GitHub")
	}
}

func TestGetHistoryImport(t *testing.T) {
	g := newSnapRig(t)
	w := g.do(http.MethodGet, "/api/history/import", "", cookie(g.l.cookie))
	var st gen.HistoryImport
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &st) != nil || st.State != "idle" || !strings.Contains(w.Body.String(), `"finishedAt":null`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
