package router

import (
	"github.com/LLM-Meter/dashboard-backend/handler"
	"github.com/LLM-Meter/dashboard-backend/middleware"
)

type DashboardRouter struct {
	handler        *handler.DashboardHandler
	authMiddleware *middleware.AuthMiddleware
}

func NewDashboardRouter(handler *handler.DashboardHandler, authMiddleware *middleware.AuthMiddleware) *DashboardRouter {
	return &DashboardRouter{
		handler:        handler,
		authMiddleware: authMiddleware,
	}
}

// func (dr *DashboardRouter) Routes() chi.Router {
// 	r := chi.NewRouter()
// 	r.Use(dr.authMiddleware.Authenticate)

// 	r.Get("/top-costs", dr.handler.GetTopCosts)

// 	return r
// }
