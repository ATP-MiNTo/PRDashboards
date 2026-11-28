//go:build e2e

package fake

import (
	"testing"
	"time"
)

func titles(t *testing.T, query string) map[string]bool {
	t.Helper()
	_, body := searchBody(query, githubConfig{}, nil, time.Now())
	out := map[string]bool{}
	for _, n := range body["data"].(map[string]any)["search"].(map[string]any)["nodes"].([]any) {
		out[n.(map[string]any)["title"].(string)] = true
	}
	return out
}

func TestSearchHonoursAssigneeAndAuthor(t *testing.T) {
	assigned := titles(t, "is:pr is:open assignee:@me archived:false")
	authored := titles(t, "is:pr is:open author:@me -assignee:@me archived:false")
	const both, authoredOnly, assignedOnly = "INP-102 Single sign-on", "WIP schema cleanup", "INP-101 Add login"
	if !assigned[both] || authored[both] {
		t.Errorf("a pull request that is assigned and authored is only in the assigned search: %v / %v", assigned, authored)
	}
	if all := titles(t, "is:pr is:open author:@me archived:false"); !all[both] {
		t.Errorf("without the exclusion the author search finds it too: %v", all)
	}
	_, body := searchBody("is:pr is:open assignee:@me archived:false", githubConfig{}, nil, time.Now())
	if body["data"].(map[string]any)["viewer"].(map[string]string)["login"] != "octocat" {
		t.Error("the search answer names the viewer")
	}
	if assigned[authoredOnly] || !authored[authoredOnly] {
		t.Errorf("an authored-only pull request is only in the author search: %v / %v", assigned, authored)
	}
	if !assigned[assignedOnly] || authored[assignedOnly] {
		t.Errorf("an assigned-only pull request is only in the assignee search: %v / %v", assigned, authored)
	}
}

func TestSearchHonoursReviewRequested(t *testing.T) {
	review := titles(t, "is:pr is:open review-requested:@me archived:false")
	assigned := titles(t, "is:pr is:open assignee:@me archived:false")
	authored := titles(t, "is:pr is:open author:@me archived:false")
	reviewOnly := []string{"Tighten rate limiter", "Fix focus ring on tabs"}
	for _, title := range reviewOnly {
		if !review[title] || assigned[title] || authored[title] {
			t.Errorf("%q is only in the review requested search: %v / %v / %v", title, review, assigned, authored)
		}
	}
	if len(review) != len(reviewOnly) {
		t.Errorf("only the review-only pull requests match review-requested:@me: %v", review)
	}
	for _, title := range []string{"INP-101 Add login", "INP-102 Single sign-on", "WIP schema cleanup"} {
		if review[title] {
			t.Errorf("%q must not be in the review requested search", title)
		}
	}
}

func TestNodesCarryAuthorUpdateTimeAndSize(t *testing.T) {
	now := time.Now()
	_, body := searchBody("is:pr is:open assignee:@me archived:false", githubConfig{}, nil, now)
	nodes := body["data"].(map[string]any)["search"].(map[string]any)["nodes"].([]any)
	if len(nodes) == 0 {
		t.Fatal("no nodes")
	}
	for _, n := range nodes {
		m := n.(map[string]any)
		author := m["author"].(map[string]any)["login"]
		if author == "" || m["updatedAt"] == nil || m["additions"] == nil || m["deletions"] == nil {
			t.Errorf("%v lacks author, updatedAt or size: %v", m["title"], m)
		}
		if m["title"] == "INP-102 Single sign-on" && author != "octocat" {
			t.Errorf("a pull request the viewer opened is by the viewer, got %v", author)
		}
		if m["title"] == "INP-101 Add login" && (m["additions"] != 214 || m["deletions"] != 38) {
			t.Errorf("fixture size %v +%v -%v", m["title"], m["additions"], m["deletions"])
		}
	}
}

func TestNodesCarryTheViewerRoleOfTheirRepository(t *testing.T) {
	roles := func(cfg githubConfig) map[string]string {
		_, body := searchBody("is:pr is:open assignee:@me archived:false", cfg, nil, time.Now())
		out := map[string]string{}
		for _, n := range body["data"].(map[string]any)["search"].(map[string]any)["nodes"].([]any) {
			repo := n.(map[string]any)["repository"].(map[string]any)
			out[repo["nameWithOwner"].(string)] = repo["viewerPermission"].(string)
		}
		return out
	}
	base := roles(githubConfig{})
	if _, ok := base["oss/lib"]; ok {
		t.Errorf("the read-only repository is only there when asked for: %v", base)
	}
	for repo, role := range base {
		if role != "WRITE" {
			t.Errorf("%s: %s, want WRITE by default", repo, role)
		}
	}
	if got := roles(githubConfig{ReadOnly: true})["oss/lib"]; got != "READ" {
		t.Errorf("oss/lib: %q, want READ", got)
	}
}

func TestImportSearchFiltersByMergedDatesAndRole(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	ids := func(q string) []string {
		_, body := searchBody(q, githubConfig{Past: true}, nil, now)
		var out []string
		for _, n := range body["data"].(map[string]any)["search"].(map[string]any)["nodes"].([]any) {
			out = append(out, n.(map[string]any)["title"].(string))
		}
		return out
	}
	// 10 days ago is 2026-11-18, 40 days ago is 2026-10-19, 200 days ago is 2026-05-12.
	if got := ids("is:pr is:merged assignee:@me merged:2026-11-01..2026-11-30"); len(got) != 1 || got[0] != "INP-101 Old login fix" {
		t.Fatalf("%v", got)
	}
	if got := ids("is:pr is:merged author:@me merged:2026-10-01..2026-11-30"); len(got) != 1 || got[0] != "OPS-12 Rotate staging keys" {
		t.Fatalf("%v", got)
	}
	if got := ids("is:pr is:merged author:@me merged:2026-05-12..2026-05-12"); len(got) != 1 {
		t.Fatalf("a single day includes the whole day: %v", got)
	}
	if got := ids("is:pr is:merged author:@me merged:2026-05-13..2026-10-18"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}
