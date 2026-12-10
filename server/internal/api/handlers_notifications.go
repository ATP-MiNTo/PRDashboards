package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/mw"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/homebase"
)

// Problem codes of the notification endpoints.
const (
	codeHomebaseDisabled    = "homebase_disabled"
	codeHomebaseUnreachable = "homebase_unreachable"
	codeInvalidRoutes       = "invalid_routes"
)

// Notifications is what the handlers need from the HomeBase notification service. A nil value is
// the same as a disabled service with the default routes. None of its methods returns the hub token.
type Notifications interface {
	Enabled() bool
	Routes() homebase.Routes
	SetRoutes(ctx context.Context, r homebase.Routes) error
	Receivers(ctx context.Context) ([]homebase.Receiver, error)
}

func (h *handlers) notificationsEnabled() bool {
	return h.cfg.Notifications != nil && h.cfg.Notifications.Enabled()
}

func toGenRoutes(r homebase.Routes) gen.NotificationRoutes {
	r = r.Normalize()
	route := func(t string) gen.NotificationRoute {
		v := r.Types[t]
		return gen.NotificationRoute{Mode: gen.NotificationRouteMode(v.Mode), To: v.To}
	}
	out := gen.NotificationRoutes{Main: r.Main}
	out.Types.PrMerged = route(homebase.TypePRMerged)
	out.Types.TicketMoved = route(homebase.TypeTicketMoved)
	out.Types.PrNew = route(homebase.TypePRNew)
	out.Types.CiFailed = route(homebase.TypeCIFailed)
	return out
}

func fromGenRoutes(g gen.NotificationRoutes) homebase.Routes {
	route := func(v gen.NotificationRoute) homebase.Route {
		return homebase.Route{Mode: homebase.Mode(v.Mode), To: v.To}
	}
	return homebase.Routes{Main: g.Main, Types: map[string]homebase.Route{
		homebase.TypePRMerged:    route(g.Types.PrMerged),
		homebase.TypeTicketMoved: route(g.Types.TicketMoved),
		homebase.TypePRNew:       route(g.Types.PrNew),
		homebase.TypeCIFailed:    route(g.Types.CiFailed),
	}}
}

func (h *handlers) GetNotifications(_ context.Context, _ gen.GetNotificationsRequestObject) (gen.GetNotificationsResponseObject, error) {
	routes := homebase.DefaultRoutes()
	if h.cfg.Notifications != nil {
		routes = h.cfg.Notifications.Routes()
	}
	return gen.GetNotifications200JSONResponse(gen.NotificationsState{Enabled: h.notificationsEnabled(), Routes: toGenRoutes(routes)}), nil
}

func (h *handlers) PutNotifications(ctx context.Context, req gen.PutNotificationsRequestObject) (gen.PutNotificationsResponseObject, error) {
	if req.Body == nil {
		return nil, problem(http.StatusBadRequest, mw.CodeInvalidBody, "")
	}
	if !h.notificationsEnabled() {
		return nil, problem(http.StatusConflict, codeHomebaseDisabled, "HomeBase did not start this app with a notification hub")
	}
	next := fromGenRoutes(*req.Body)
	if err := next.Validate(); err != nil {
		return nil, problem(http.StatusUnprocessableEntity, codeInvalidRoutes, err.Error())
	}
	if err := h.cfg.Notifications.SetRoutes(ctx, next); err != nil {
		return nil, err
	}
	return gen.PutNotifications200JSONResponse(toGenRoutes(h.cfg.Notifications.Routes())), nil
}

func (h *handlers) GetNotificationReceivers(ctx context.Context, _ gen.GetNotificationReceiversRequestObject) (gen.GetNotificationReceiversResponseObject, error) {
	if !h.notificationsEnabled() {
		return nil, problem(http.StatusConflict, codeHomebaseDisabled, "HomeBase did not start this app with a notification hub")
	}
	list, err := h.cfg.Notifications.Receivers(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		var he *homebase.Error
		code := "unreachable"
		if errors.As(err, &he) {
			code = he.Code
		}
		// The hub's own words are never passed on, only that it did not answer well.
		h.cfg.Log.WarnContext(ctx, "homebase receivers failed", "code", code)
		return nil, problem(http.StatusBadGateway, codeHomebaseUnreachable, "the HomeBase hub did not answer")
	}
	out := gen.NotificationReceivers{Receivers: make([]gen.NotificationReceiver, len(list))}
	for i, r := range list {
		out.Receivers[i] = gen.NotificationReceiver{Id: r.ID, Name: r.Name, Accepts: r.Accepts, Running: r.Running}
	}
	return gen.GetNotificationReceivers200JSONResponse(out), nil
}
