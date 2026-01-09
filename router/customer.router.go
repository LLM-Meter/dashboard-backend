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

	r.Post("/register", cr.handler.Register)

	r.Group(func(r chi.Router) {
		r.Use(cr.authMiddleware.Authenticate)
		
		r.Get("/me", cr.handler.GetMe)
		r.Put("/me", cr.handler.Update)
		r.Post("/regenerate-key", cr.handler.RegenerateAPIKey)
	})

	return r
}

