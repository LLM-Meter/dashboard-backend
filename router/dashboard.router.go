package router

import (
	"github.com/LLM-Meter/dashboard-backend/handler"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/go-chi/chi/v5"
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

func (dr *DashboardRouter) Routes() chi.Router {
	r := chi.NewRouter()
	r.Use(dr.authMiddleware.Authenticate)

	r.Get("/cost-overview", dr.handler.GetCostOverview)
	r.Get("/total-cost-timeseries", dr.handler.GetTotalCostTimeseries)
	r.Get("/ai-cost-timeseries-by-dimension", dr.handler.GetAICostTimeseriesByDimension)
	r.Get("/total-ai-cost-by-dimension", dr.handler.GetTotalAICostByDimension)

	return r
}
