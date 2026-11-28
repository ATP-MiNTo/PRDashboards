package poller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/auth"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/events"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/github"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/linking"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

// Problem codes of a failed history import.
const (
	ImportNotConnected = "not_connected"
	ImportRateLimited  = "rate_limited"
	ImportUpstream     = "upstream_error"
	ImportCancelled    = "cancelled"
)

const (
	// importMaxWait is the longest the import waits for a rate limit to reset before it gives up.
	importMaxWait = 15 * time.Minute
	// importRetries is how often one window is asked again after a rate limit answer.
	importRetries = 3
	// progressEvery is the shortest time between two progress events of the import.
	progressEvery = 250 * time.Millisecond
	day           = 24 * time.Hour
)

var errIncomplete = errors.New("github returned an incomplete page")

// HistoryImport is the status of the import: the running job, else the last finished one, else idle.
func (p *Poller) HistoryImport(ctx context.Context) gen.HistoryImport {
	p.mu.Lock()
	loaded := p.impLoad
	p.mu.Unlock()
	if !loaded {
		var stored gen.HistoryImport
		raw, err := p.cfg.Store.HistoryImportState(ctx)
		if err == nil && raw != nil {
			err = json.Unmarshal(raw, &stored)
		}
		if err != nil {
			p.cfg.Log.WarnContext(ctx, "read the history import status", "err", err)
		}
		p.mu.Lock()
		if !p.impLoad && !p.impRun && err == nil && raw != nil {
			p.imp = stored
		}
		p.impLoad = err == nil
		p.mu.Unlock()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.imp.State == "" {
		return gen.HistoryImport{State: "idle"}
	}
	return p.imp
}

// StartHistoryImport starts the import of the pull requests merged from the day since (a UTC date)
// until today, or returns the status of the one that runs. Windows are calendar months.
func (p *Poller) StartHistoryImport(since time.Time) gen.HistoryImport {
	now := p.cfg.Clock().UTC()
	windows := importWindows(since, now)
	p.mu.Lock()
	if p.impRun || p.closed {
		defer p.mu.Unlock()
		return p.imp
	}
	day0 := openapi_types.Date{Time: since.UTC().Truncate(day)}
	p.imp = gen.HistoryImport{State: "running", Since: &day0, WindowsTotal: len(windows)}
	p.impRun = true
	ctx := p.base
	p.flights.Add(1)
	status := p.imp
	p.mu.Unlock()
	p.publishImport(status)
	go p.runImport(ctx, windows)
	return status
}

// importWindows splits [since, today] into calendar months, each as its first and last day.
func importWindows(since, today time.Time) [][2]time.Time {
	var out [][2]time.Time
	start := since.UTC().Truncate(day)
	last := today.UTC().Truncate(day)
	for !start.After(last) {
		end := time.Date(start.Year(), start.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		if end.After(last) {
			end = last
		}
		out = append(out, [2]time.Time{start, end})
		start = end.Add(day)
	}
	return out
}

func (p *Poller) publishImport(s gen.HistoryImport) {
	if p.cfg.Publisher != nil {
		_ = p.cfg.Publisher.Publish(events.HistoryImport, s)
	}
}

func (p *Poller) runImport(ctx context.Context, windows [][2]time.Time) {
	defer p.flights.Done()
	imported, err := p.importAll(ctx, windows)
	now := p.cfg.Clock()
	p.mu.Lock()
	p.imp.FinishedAt = &now
	p.imp.Imported = imported
	if err != nil {
		code := importCode(err)
		p.imp.State, p.imp.Error = "failed", &code
		p.cfg.Log.Warn("history import failed", "code", code, "err", err)
	} else {
		p.imp.State = "done"
	}
	p.impRun = false
	status := p.imp
	p.mu.Unlock()
	raw, merr := json.Marshal(status)
	if merr == nil {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		merr = p.cfg.Store.SaveHistoryImportState(sctx, raw)
		cancel()
	}
	if merr != nil {
		p.cfg.Log.Warn("save the history import status", "err", merr)
	}
	p.publishImport(status)
}

func importCode(err error) string {
	var rl *github.RateLimitedError
	switch {
	case errors.As(err, &rl):
		return ImportRateLimited
	case errors.Is(err, auth.ErrNotConnected), errors.Is(err, auth.ErrNeedsReconnect), errors.Is(err, github.ErrBadCredentials):
		return ImportNotConnected
	case errors.Is(err, context.Canceled):
		return ImportCancelled
	}
	return ImportUpstream
}

// importAll reads every window from GitHub, looks the tickets up with Jira once, and records all
// rows in one transaction. It returns how many pull requests were new.
func (p *Poller) importAll(ctx context.Context, windows [][2]time.Time) (int, error) {
	creds, err := p.cfg.Accounts.GitHubTokens(ctx)
	if err != nil {
		return 0, err
	}
	var tokens []string
	for _, c := range creds {
		cred, err := p.cfg.Accounts.GitHubToken(ctx, c.ID)
		if errors.Is(err, auth.ErrNotConnected) || errors.Is(err, auth.ErrTokenNotFound) {
			continue // removed since the list was read
		}
		if err != nil {
			return 0, err
		}
		tokens = append(tokens, cred.Token)
	}
	if len(tokens) == 0 {
		return 0, auth.ErrNotConnected
	}
	var prs []github.PR
	at := map[string]int{}
	lastEvent := time.Now()
	for i, w := range windows {
		for _, token := range tokens {
			got, err := p.importWindow(ctx, token, w[0], w[1])
			if err != nil {
				return 0, err
			}
			for _, pr := range got {
				if pr.MergedAt == nil {
					continue
				}
				if j, dup := at[pr.ID]; dup {
					for _, r := range pr.Roles {
						if !slices.Contains(prs[j].Roles, r) {
							prs[j].Roles = append(prs[j].Roles, r)
						}
					}
					continue
				}
				at[pr.ID] = len(prs)
				prs = append(prs, pr)
			}
		}
		p.mu.Lock()
		p.imp.WindowsDone = i + 1
		status := p.imp
		p.mu.Unlock()
		// A burst of events would overflow a browser's buffer on the hub and drop it, so progress
		// is announced at most every progressEvery; the start and the end are always announced.
		if time.Since(lastEvent) >= progressEvery {
			lastEvent = time.Now()
			p.publishImport(status)
		}
	}
	p.runMu.Lock()
	defer p.runMu.Unlock()
	return p.cfg.Store.RecordHistory(ctx, p.importRows(ctx, prs))
}

// importWindow reads one window. A window GitHub caps is split in halves, down to one day.
func (p *Poller) importWindow(ctx context.Context, token string, first, last time.Time) ([]github.PR, error) {
	res, err := p.searchWindow(ctx, token, first, last)
	if err != nil {
		return nil, err
	}
	if res.Incomplete {
		return nil, errIncomplete
	}
	if !res.Capped || !first.Before(last) {
		return res.PRs, nil
	}
	mid := first.Add(last.Sub(first) / day / 2 * day)
	left, err := p.importWindow(ctx, token, first, mid)
	if err != nil {
		return nil, err
	}
	right, err := p.importWindow(ctx, token, mid.Add(day), last)
	return slices.Concat(left, right), err
}

// searchWindow runs the two searches of one window between refreshes. It waits while the rate limit
// budget is low and after a rate limit answer, and gives up when the wait is longer than
// importMaxWait or the answers keep coming.
func (p *Poller) searchWindow(ctx context.Context, token string, first, last time.Time) (github.SearchResult, error) {
	for attempt := 0; ; attempt++ {
		p.mu.Lock()
		rl := p.rl
		p.mu.Unlock()
		if now := p.cfg.Clock(); rl.Low() && now.Before(rl.ResetAt) {
			if wait := rl.ResetAt.Sub(now); wait > importMaxWait {
				return github.SearchResult{}, &github.RateLimitedError{RetryAfter: wait, ResetAt: rl.ResetAt}
			} else if err := p.pause(ctx, wait); err != nil {
				return github.SearchResult{}, err
			}
		}
		p.runMu.Lock()
		res, err := p.cfg.GitHub.MergedBetween(ctx, token, first, last)
		p.runMu.Unlock()
		var limited *github.RateLimitedError
		if errors.As(err, &limited) && attempt < importRetries {
			wait := limited.RetryAfter
			if wait <= 0 {
				wait, _ = p.cfg.Backoff.Delay(http.Header(nil), attempt)
			}
			if wait > importMaxWait {
				return res, err
			}
			if perr := p.pause(ctx, wait); perr != nil {
				return res, perr
			}
			continue
		}
		if err == nil && res.RateLimit.Limit > 0 {
			p.mu.Lock()
			p.rl = res.RateLimit
			p.mu.Unlock()
		}
		return res, err
	}
}

func (p *Poller) pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.cfg.After(d):
		return nil
	}
}

// importRows turns the pull requests into history rows. Ticket keys come from the branch, then the
// title, kept only when the project exists if the project list is at hand. Their statuses are one
// Jira lookup (one JQL per 100 keys); without Jira the status is unknown. Every ticket is "left".
func (p *Poller) importRows(ctx context.Context, prs []github.PR) []store.HistoryRow {
	p.mu.Lock()
	projects := p.jira.projects
	p.mu.Unlock()
	keysOf := make([][]string, len(prs))
	var all []string
	for i, pr := range prs {
		for _, l := range linking.Resolve(linking.Input{HeadRef: pr.HeadRef, Title: pr.Title}, projects).Links {
			keysOf[i] = append(keysOf[i], l.Key)
		}
		all = append(all, keysOf[i]...)
	}
	slices.Sort(all)
	all = slices.Compact(all)
	status := map[string]string{}
	if site, err := p.cfg.Accounts.JiraSite(ctx); err == nil && len(all) > 0 {
		if res, err := p.cfg.Jira.Search(ctx, site.ID, all); err != nil {
			p.cfg.Log.WarnContext(ctx, "history import ticket lookup failed", "err", err)
		} else {
			for k, issue := range res.Issues {
				status[k] = issue.Status
			}
		}
	}
	rows := make([]store.HistoryRow, len(prs))
	for i, pr := range prs {
		row := store.HistoryRow{
			PRID: pr.ID, Repo: pr.Repo.NameWithOwner, Number: pr.Number, Title: pr.Title, MergedAt: pr.MergedAt.Unix(),
			Additions: &pr.Additions, Deletions: &pr.Deletions, Roles: pr.Roles, Source: store.SourceImport,
		}
		if pr.Author != "" {
			row.Author = &pr.Author
		}
		for _, k := range keysOf[i] {
			t := store.HistoryTicket{Key: k, Outcome: store.OutcomeLeft}
			if s, ok := status[k]; ok && s != "" {
				t.Status = &s
			}
			row.Tickets = append(row.Tickets, t)
		}
		rows[i] = row
	}
	return rows
}
