package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/mw"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

const maxNoteLen = 2000

// notesBody answers with every note of the open pull requests. The text of a note is never logged.
func (h *handlers) notesBody(ctx context.Context) (gen.Notes, error) {
	notes, err := h.cfg.Store.Notes(ctx)
	return gen.Notes{Notes: notes}, err
}

func (h *handlers) GetNotes(ctx context.Context, _ gen.GetNotesRequestObject) (gen.GetNotesResponseObject, error) {
	out, err := h.notesBody(ctx)
	if err != nil {
		return nil, err
	}
	return gen.GetNotes200JSONResponse(out), nil
}

func (h *handlers) PutPrNote(ctx context.Context, req gen.PutPrNoteRequestObject) (gen.PutPrNoteResponseObject, error) {
	if req.Body == nil {
		return nil, problem(http.StatusBadRequest, mw.CodeInvalidBody, "")
	}
	text := strings.TrimSpace(req.Body.Text)
	if utf8.RuneCountInString(text) > maxNoteLen {
		return nil, problem(http.StatusUnprocessableEntity, mw.CodeInvalidBody, "a note is at most 2000 characters")
	}
	if err := h.cfg.Store.SetNote(ctx, req.Id, text); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, problem(http.StatusNotFound, mw.CodeNotFound, "")
		}
		return nil, err
	}
	out, err := h.notesBody(ctx)
	if err != nil {
		return nil, err
	}
	return gen.PutPrNote200JSONResponse(out), nil
}

func (h *handlers) ImportNotes(ctx context.Context, req gen.ImportNotesRequestObject) (gen.ImportNotesResponseObject, error) {
	if req.Body == nil {
		return nil, problem(http.StatusBadRequest, mw.CodeInvalidBody, "")
	}
	for _, text := range req.Body.Notes {
		if utf8.RuneCountInString(strings.TrimSpace(text)) > maxNoteLen {
			return nil, problem(http.StatusUnprocessableEntity, mw.CodeInvalidBody, "a note is at most 2000 characters")
		}
	}
	if err := h.cfg.Store.ImportNotes(ctx, req.Body.Notes); err != nil {
		return nil, err
	}
	out, err := h.notesBody(ctx)
	if err != nil {
		return nil, err
	}
	return gen.ImportNotes200JSONResponse(out), nil
}
