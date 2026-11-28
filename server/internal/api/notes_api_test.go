package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

func notesRig(t *testing.T) *snapRig {
	t.Helper()
	g := newSnapRig(t, prRow("PR_1"), prRow("PR_2"))
	if err := g.store.SaveRefresh(context.Background(), store.Refresh{
		Now: g.clock.Now(), DefaultMethod: "merge", Version: 1, Snapshot: []byte("x"),
		Repos: []store.RepoRow{{ID: "R1", NameWithOwner: "acme/web"}},
		PRs: []store.PRRow{
			{ID: "PR_1", RepoID: "R1", Number: 1, Title: "t", HeadBranch: "h", BaseBranch: "main", HeadSHA: "s"},
			{ID: "PR_2", RepoID: "R1", Number: 2, Title: "t", HeadBranch: "h2", BaseBranch: "main", HeadSHA: "s2"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	return g
}

func decodeNotes(t *testing.T, body string) map[string]string {
	t.Helper()
	var out gen.Notes
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Notes == nil {
		t.Fatalf("%s %v", body, err)
	}
	return out.Notes
}

func TestPutPrNoteStoresReadsAndDeletesWithoutRelinkOrRefresh(t *testing.T) {
	g := notesRig(t)
	put := func(id, body string) (int, string) {
		w := g.do(http.MethodPut, "/api/prs/"+id+"/note", body, g.l.write()...)
		return w.Code, w.Body.String()
	}
	if code, body := put("PR_1", `{"text":"  look at this  "}`); code != http.StatusOK || decodeNotes(t, body)["PR_1"] != "look at this" {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := put("PR_2", `{"text":"second"}`); code != http.StatusOK || len(decodeNotes(t, body)) != 2 {
		t.Fatalf("%d %s", code, body)
	}
	w := g.do(http.MethodGet, "/api/notes", "", cookie(g.l.cookie))
	if got := decodeNotes(t, w.Body.String()); w.Code != http.StatusOK || got["PR_1"] != "look at this" || got["PR_2"] != "second" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if code, body := put("PR_1", `{"text":" \n "}`); code != http.StatusOK || len(decodeNotes(t, body)) != 1 || decodeNotes(t, body)["PR_1"] != "" {
		t.Fatalf("delete: %d %s", code, body)
	}
	if code, body := put("PR_2", `{"text":""}`); code != http.StatusOK || len(decodeNotes(t, body)) != 0 || !strings.Contains(body, `"notes":{}`) {
		t.Fatalf("delete last: %d %s", code, body)
	}
	if triggers, relinks, reschedules := g.p.counts(); triggers+relinks+reschedules != 0 {
		t.Fatalf("a note write woke the poller: %d %d %d", triggers, relinks, reschedules)
	}
}

func TestPutPrNoteRejections(t *testing.T) {
	g := notesRig(t)
	put := func(id, body string, opts ...reqOpt) *httptest.ResponseRecorder {
		return g.do(http.MethodPut, "/api/prs/"+id+"/note", body, opts...)
	}
	wantProblem(t, put("PR_404", `{"text":"x"}`, g.l.write()...), http.StatusNotFound, "not_found")
	wantProblem(t, put("PR_404", `{"text":""}`, g.l.write()...), http.StatusNotFound, "not_found")
	if w := put("PR_1", `{"text":"`+strings.Repeat("x", 2001)+`"}`, g.l.write()...); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("too long: %d %s", w.Code, w.Body)
	}
	if w := put("PR_1", `{"text":"`+strings.Repeat("é", 2000)+`"}`, g.l.write()...); w.Code != http.StatusOK {
		t.Fatalf("2000 characters: %d %s", w.Code, w.Body)
	}
	for _, body := range []string{`{}`, `{"text":1}`, `{"text":"a","x":1}`} {
		if w := put("PR_1", body, g.l.write()...); w.Code != http.StatusBadRequest && w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	wantProblem(t, put("PR_1", `{"text":"x"}`, cookie(g.l.cookie)), http.StatusForbidden, "bad_csrf")
	wantProblem(t, put("PR_1", `{"text":"x"}`), http.StatusUnauthorized, "unauthenticated")
	wantProblem(t, g.do(http.MethodGet, "/api/notes", ""), http.StatusUnauthorized, "unauthenticated")
	if n, err := g.store.Notes(context.Background()); err != nil || len(n) != 1 {
		t.Fatalf("only the 2000 character note is stored: %v %v", n, err)
	}
	if triggers, relinks, reschedules := g.p.counts(); triggers+relinks+reschedules != 0 {
		t.Fatalf("the poller was woken: %d %d %d", triggers, relinks, reschedules)
	}
}

func TestImportNotesAddsMissingOnes(t *testing.T) {
	g := notesRig(t)
	if err := g.store.SetNote(context.Background(), "PR_1", "server"); err != nil {
		t.Fatal(err)
	}
	w := g.do(http.MethodPut, "/api/notes", `{"notes":{"PR_1":"browser","PR_2":"imported","PR_404":"gone"}}`, g.l.write()...)
	got := decodeNotes(t, w.Body.String())
	if w.Code != http.StatusOK || len(got) != 2 || got["PR_1"] != "server" || got["PR_2"] != "imported" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := g.do(http.MethodPut, "/api/notes", `{"notes":{"PR_2":"`+strings.Repeat("x", 2001)+`"}}`, g.l.write()...); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("too long: %d %s", w.Code, w.Body)
	}
	wantProblem(t, g.do(http.MethodPut, "/api/notes", `{"notes":{}}`, cookie(g.l.cookie)), http.StatusForbidden, "bad_csrf")
	if triggers, relinks, reschedules := g.p.counts(); triggers+relinks+reschedules != 0 {
		t.Fatalf("the poller was woken: %d %d %d", triggers, relinks, reschedules)
	}
}

func TestPutPrNoteForAPullRequestThatIsNotOpen(t *testing.T) {
	g := notesRig(t)
	if err := g.store.SaveRefresh(context.Background(), store.Refresh{
		Now: g.clock.Now(), DefaultMethod: "merge", Version: 2, Snapshot: []byte("x"),
		Repos:    []store.RepoRow{{ID: "R1", NameWithOwner: "acme/web"}},
		PRs:      []store.PRRow{{ID: "PR_1", RepoID: "R1", Number: 1, Title: "t", HeadBranch: "h", BaseBranch: "main", HeadSHA: "s"}},
		Resolved: []store.Resolution{{ID: "PR_2", State: "merged"}},
	}); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, g.do(http.MethodPut, "/api/prs/PR_2/note", `{"text":"late"}`, g.l.write()...), http.StatusNotFound, "not_found")
	if w := g.do(http.MethodPut, "/api/prs/PR_1/note", `{"text":"open"}`, g.l.write()...); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
