package github_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/github"
)

var (
	importFrom = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	importTo   = time.Date(2026, 3, 31, 23, 0, 0, 0, time.UTC)
)

func TestMergedBetweenAsksTwoSearchesWithTheLeanQueryAndDates(t *testing.T) {
	c, rec := serveSearch(t, "import_page1", "import_page2")
	res, err := c.MergedBetween(context.Background(), "tok", importFrom, importTo)
	if err != nil {
		t.Fatal(err)
	}
	qs := rec.queries()
	if len(qs) != 4 || qs[0] != "is:pr is:merged assignee:@me merged:2026-03-01..2026-03-31" ||
		qs[2] != "is:pr is:merged author:@me merged:2026-03-01..2026-03-31" {
		t.Fatalf("%q", qs)
	}
	for _, r := range rec.all() {
		if !strings.Contains(r.Query, "ImportedPullRequests") || strings.Contains(r.Query, "statusCheckRollup") || strings.Contains(r.Query, "latestReviews") {
			t.Fatalf("not the lean query: %s", r.Query)
		}
	}
	// Both searches return PR_1..PR_3 (pagination followed), so three pull requests with two roles.
	if len(res.PRs) != 3 || res.Capped || res.Requests != 4 {
		t.Fatalf("%+v", res)
	}
	p := res.PRs[0]
	if p.ID != "PR_1" || p.Number != 1 || p.Title != "INP-1 change" || p.Author != "ana" || p.Additions != 11 || p.Deletions != 1 ||
		p.HeadRef != "feat/INP-1" || p.Repo.NameWithOwner != "acme/web" || p.Repo.ID != "R_web" || len(p.Roles) != 2 ||
		p.MergedAt == nil || !p.MergedAt.Equal(time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", p)
	}
	if res.PRs[1].Author != "" {
		t.Fatalf("a deleted account has no author: %+v", res.PRs[1])
	}
}

func TestMergedBetweenReportsTheCap(t *testing.T) {
	c, _ := serveSearch(t, "import_capped")
	res, err := c.MergedBetween(context.Background(), "tok", importFrom, importFrom)
	if err != nil || !res.Capped {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestMergedBetweenErrors(t *testing.T) {
	c, _ := serveSearch(t, "search_open_graphql_rate_limited")
	var rl *github.RateLimitedError
	if _, err := c.MergedBetween(context.Background(), "tok", importFrom, importTo); !errors.As(err, &rl) {
		t.Fatalf("%v", err)
	}
	c, _ = serveSearch(t, "viewer_bad_credentials")
	if _, err := c.MergedBetween(context.Background(), "tok", importFrom, importTo); !errors.Is(err, github.ErrBadCredentials) {
		t.Fatalf("%v", err)
	}
}
