package router

import (
	"github.com/LLM-Meter/dashboard-backend/handler"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/go-chi/chi/v5"
)

type CustomerRouter struct {
	handler        *handler.CustomerHandler
	authMiddleware *middleware.AuthMiddleware
}

func NewCustomerRouter(handler *handler.CustomerHandler, authMiddleware *middleware.AuthMiddleware) *CustomerRouter {
	return &CustomerRouter{
		handler:        handler,
		authMiddleware: authMiddleware,
	}
}

func (cr *CustomerRouter) Routes() chi.Router {
	r := chi.NewRouter()
	r.Use(cr.authMiddleware.RequireSession)

	r.Get("/me", cr.handler.GetMe)
	r.Put("/me", cr.handler.Update)
	r.Post("/me/api-key", cr.handler.CreateAPIKey)
	r.Post("/me/api-key/rotate", cr.handler.RotateAPIKey)

	return r
}
