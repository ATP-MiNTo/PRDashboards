package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/mw"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/update"
)

// Problem codes of the update endpoints.
const (
	codeUpdateUnsupported    = "update_unsupported"
	codeUpdateNotInstallable = "update_not_installable"
	codeUpdateNone           = "update_none"
	codeUpdateBusy           = "update_busy"
)

// Updates is what the handlers need from the update service. A nil value is the same as a service
// that is not supported (not the desktop app).
type Updates interface {
	Snapshot() update.Snapshot
	Check() (update.Snapshot, error)
	Install() (update.Snapshot, error)
	SetPaused(ctx context.Context, paused bool) (update.Snapshot, error)
}

func toGenUpdate(s update.Snapshot) gen.UpdateState {
	out := gen.UpdateState{
		Supported:   s.Supported,
		Installable: s.Installable,
		State:       gen.UpdateStateState(s.State),
		Current:     s.Current,
		Latest:      s.Latest,
		Entries:     make([]gen.UpdateEntry, len(s.Entries)),
		Paused:      s.Paused,
		LastChecked: s.LastChecked,
		Message:     s.Message,
	}
	for i, e := range s.Entries {
		ge := gen.UpdateEntry{Version: e.Version, Date: e.Date, Groups: make([]gen.UpdateGroup, len(e.Groups))}
		for j, g := range e.Groups {
			ge.Groups[j] = gen.UpdateGroup{Title: g.Title, Items: g.Items}
		}
		out.Entries[i] = ge
	}
	return out
}

// updateProblem maps the typed refusals of the update service to 409 problems.
func updateProblem(err error) error {
	switch {
	case errors.Is(err, update.ErrUnsupported):
		return problem(http.StatusConflict, codeUpdateUnsupported, "updates are only available in the desktop app")
	case errors.Is(err, update.ErrNotInstallable):
		return problem(http.StatusConflict, codeUpdateNotInstallable, "this copy cannot install updates")
	case errors.Is(err, update.ErrNoUpdate):
		return problem(http.StatusConflict, codeUpdateNone, "no update is available")
	case errors.Is(err, update.ErrBusy):
		return problem(http.StatusConflict, codeUpdateBusy, "a merge, a transition or a refresh is running")
	}
	return err
}

func (h *handlers) unsupportedUpdate() error {
	return problem(http.StatusConflict, codeUpdateUnsupported, "updates are only available in the desktop app")
}

func (h *handlers) GetUpdate(_ context.Context, _ gen.GetUpdateRequestObject) (gen.GetUpdateResponseObject, error) {
	if h.cfg.Updates == nil {
		return gen.GetUpdate200JSONResponse(toGenUpdate(update.Snapshot{State: update.Idle, Current: h.cfg.Version})), nil
	}
	return gen.GetUpdate200JSONResponse(toGenUpdate(h.cfg.Updates.Snapshot())), nil
}

func (h *handlers) CheckUpdate(_ context.Context, _ gen.CheckUpdateRequestObject) (gen.CheckUpdateResponseObject, error) {
	if h.cfg.Updates == nil {
		return nil, h.unsupportedUpdate()
	}
	snap, err := h.cfg.Updates.Check()
	if err != nil {
		return nil, updateProblem(err)
	}
	return gen.CheckUpdate202JSONResponse(toGenUpdate(snap)), nil
}

func (h *handlers) InstallUpdate(_ context.Context, _ gen.InstallUpdateRequestObject) (gen.InstallUpdateResponseObject, error) {
	if h.cfg.Updates == nil {
		return nil, h.unsupportedUpdate()
	}
	snap, err := h.cfg.Updates.Install()
	if err != nil {
		return nil, updateProblem(err)
	}
	return gen.InstallUpdate202JSONResponse(toGenUpdate(snap)), nil
}

func (h *handlers) PutUpdatePause(ctx context.Context, req gen.PutUpdatePauseRequestObject) (gen.PutUpdatePauseResponseObject, error) {
	if req.Body == nil {
		return nil, problem(http.StatusBadRequest, mw.CodeInvalidBody, "")
	}
	if h.cfg.Updates == nil {
		return nil, h.unsupportedUpdate()
	}
	snap, err := h.cfg.Updates.SetPaused(ctx, req.Body.Paused)
	if err != nil {
		return nil, updateProblem(err)
	}
	return gen.PutUpdatePause200JSONResponse(toGenUpdate(snap)), nil
}
