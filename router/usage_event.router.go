package router

import (
	"github.com/LLM-Meter/dashboard-backend/handler"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/go-chi/chi/v5"
)

type UsageEventRouter struct {
	handler        *handler.UsageEventHandler
	authMiddleware *middleware.AuthMiddleware
}

func NewUsageEventRouter(handler *handler.UsageEventHandler, authMiddleware *middleware.AuthMiddleware) *UsageEventRouter {
	return &UsageEventRouter{
		handler:        handler,
		authMiddleware: authMiddleware,
	}
}

func (ur *UsageEventRouter) Routes() chi.Router {
	r := chi.NewRouter()
	r.Use(ur.authMiddleware.Authenticate)

	r.Post("/", ur.handler.CreateEvent)
	r.Post("/batch", ur.handler.CreateEventsBatch)

	return r
}

