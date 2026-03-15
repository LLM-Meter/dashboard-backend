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
	r.Get("/models", dr.handler.GetLLMModels)
	r.Get("/aggregators", dr.handler.GetAggregators)
	r.Get("/overview-cards", dr.handler.GetOverviewCards)
	r.Post("/overview-cards", dr.handler.CreateOverviewCard)
	r.Get("/timeseries-graphs", dr.handler.GetTimeseriesGraphs)
	r.Post("/timeseries-graphs", dr.handler.CreateTimeseriesGraph)
	r.Get("/top-cost-by-dimension-graphs", dr.handler.GetTopCostByDimensionGraphs)
	r.Post("/top-cost-by-dimension-graphs", dr.handler.CreateTopCostByDimensionGraph)

	return r
}
