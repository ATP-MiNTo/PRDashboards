package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/mw"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/auth"
)

const (
	maxHistorySpan = 10 * 366 * 24 * time.Hour
	importDefault  = 365
	importMaxYears = 5
)

// GetHistory reads the merged pull requests of a range from the database. The titles are data of the
// response and are never logged.
func (h *handlers) GetHistory(ctx context.Context, req gen.GetHistoryRequestObject) (gen.GetHistoryResponseObject, error) {
	from, to := req.Params.From, req.Params.To
	switch {
	case to <= from:
		return nil, problem(http.StatusUnprocessableEntity, mw.CodeInvalidRequest, "to must be after from")
	case time.Duration(to-from)*time.Second > maxHistorySpan:
		return nil, problem(http.StatusUnprocessableEntity, mw.CodeInvalidRequest, "the range is at most 10 years")
	}
	page, err := h.cfg.Store.History(ctx, time.Unix(from, 0), time.Unix(to, 0))
	if err != nil {
		return nil, err
	}
	out := gen.HistoryPage{Items: make([]gen.HistoryItem, len(page.Items)), Truncated: page.Truncated}
	for i, e := range page.Items {
		item := gen.HistoryItem{
			PrId: e.PRID, Repo: e.Repo, Number: e.Number, Title: e.Title, Author: e.Author,
			MergedAt: time.Unix(e.MergedAt, 0).UTC(), Additions: e.Additions, Deletions: e.Deletions,
			Source: e.Source, Roles: e.Roles,
			Tickets: make([]gen.HistoryTicket, len(e.Tickets)),
		}
		for j, t := range e.Tickets {
			item.Tickets[j] = gen.HistoryTicket{Key: t.Key, Status: t.Status, Outcome: t.Outcome, RetryId: t.RetryID}
		}
		out.Items[i] = item
	}
	return gen.GetHistory200JSONResponse(out), nil
}

func (h *handlers) GetHistoryImport(ctx context.Context, _ gen.GetHistoryImportRequestObject) (gen.GetHistoryImportResponseObject, error) {
	return gen.GetHistoryImport200JSONResponse(h.cfg.Poller.HistoryImport(ctx)), nil
}

// StartHistoryImport validates the first day, checks that GitHub is connected, and starts the one
// background job, or returns the running one.
func (h *handlers) StartHistoryImport(ctx context.Context, req gen.StartHistoryImportRequestObject) (gen.StartHistoryImportResponseObject, error) {
	today := h.cfg.Clock().UTC().Truncate(24 * time.Hour)
	since := today.AddDate(0, 0, -importDefault)
	if req.Body != nil && req.Body.Since != nil {
		since = req.Body.Since.Time.UTC().Truncate(24 * time.Hour)
		switch {
		case since.After(today):
			return nil, problem(http.StatusUnprocessableEntity, mw.CodeInvalidRequest, "since is in the future")
		case since.Before(today.AddDate(-importMaxYears, 0, 0)):
			return nil, problem(http.StatusUnprocessableEntity, mw.CodeInvalidRequest, "since is more than 5 years back")
		}
	}
	if running := h.cfg.Poller.HistoryImport(ctx); running.State == "running" {
		return gen.StartHistoryImport202JSONResponse(running), nil
	}
	if creds, err := h.cfg.Accounts.GitHubTokens(ctx); err != nil || len(creds) == 0 {
		if err == nil {
			err = auth.ErrNotConnected
		}
		if errors.Is(err, auth.ErrNotConnected) || errors.Is(err, auth.ErrNeedsReconnect) {
			return nil, problem(http.StatusConflict, codeNotConnected, "GitHub is not connected")
		}
		return nil, err
	}
	return gen.StartHistoryImport202JSONResponse(h.cfg.Poller.StartHistoryImport(since)), nil
}
