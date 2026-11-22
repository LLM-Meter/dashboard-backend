package router

import (
	"github.com/LLM-Meter/dashboard-backend/handler"
	"github.com/go-chi/chi/v5"
)

type AuthRouter struct {
	handler *handler.AuthHandler
}

func NewAuthRouter(handler *handler.AuthHandler) *AuthRouter {
	return &AuthRouter{handler: handler}
}

func (ar *AuthRouter) Routes() chi.Router {
	r := chi.NewRouter()

	r.Post("/register", ar.handler.Register)
	r.Post("/login", ar.handler.Login)

	return r
}
