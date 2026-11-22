package router

import (
	"github.com/LLM-Meter/dashboard-backend/handler"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/go-chi/chi/v5"
)

type AlertRouter struct {
	handler        *handler.AlertHandler
	authMiddleware *middleware.AuthMiddleware
}

func NewAlertRouter(handler *handler.AlertHandler, authMiddleware *middleware.AuthMiddleware) *AlertRouter {
	return &AlertRouter{
		handler:        handler,
		authMiddleware: authMiddleware,
	}
}

func (ar *AlertRouter) Routes() chi.Router {
	r := chi.NewRouter()
	r.Use(ar.authMiddleware.RequireSession)

	r.Get("/", ar.handler.ListAlerts)
	r.Get("/summary", ar.handler.Summary)
	r.Post("/{id}/resolve", ar.handler.ResolveAlert)
	r.Get("/rules", ar.handler.ListRules)
	r.Post("/rules", ar.handler.CreateRule)
	r.Put("/rules/{id}", ar.handler.UpdateRule)
	r.Delete("/rules/{id}", ar.handler.DeleteRule)

	return r
}
