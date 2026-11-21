package router

import (
	"github.com/LLM-Meter/dashboard-backend/handler"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/go-chi/chi/v5"
)

type AdminRouter struct {
	handler         *handler.AdminHandler
	adminMiddleware *middleware.AdminMiddleware
}

func NewAdminRouter(handler *handler.AdminHandler, adminMiddleware *middleware.AdminMiddleware) *AdminRouter {
	return &AdminRouter{
		handler:         handler,
		adminMiddleware: adminMiddleware,
	}
}

func (ar *AdminRouter) Routes() chi.Router {
	r := chi.NewRouter()
	r.Use(ar.adminMiddleware.Authenticate)

	r.Get("/llm-models", ar.handler.ListLLMModels)
	r.Post("/llm-models", ar.handler.CreateLLMModelVersion)
	r.Patch("/llm-models", ar.handler.PatchLLMModel)

	return r
}
