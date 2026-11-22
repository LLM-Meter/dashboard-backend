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
	r.Use(dr.authMiddleware.RequireSession)

	r.Post("/cost-overview", dr.handler.GetCostOverview)
	r.Get("/total-cost-timeseries", dr.handler.GetTotalCostTimeseries)
	r.Get("/ai-cost-timeseries-by-dimension", dr.handler.GetAICostTimeseriesByDimension)
	r.Get("/total-ai-cost-by-dimension", dr.handler.GetTotalAICostByDimension)
	r.Get("/models", dr.handler.GetLLMModels)
	r.Get("/unpriced-models", dr.handler.GetUnpricedModels)
	r.Get("/aggregators", dr.handler.GetAggregators)
	r.Get("/overview-cards", dr.handler.GetOverviewCards)
	r.Post("/overview-cards", dr.handler.CreateOverviewCard)
	r.Delete("/overview-cards/{id}", dr.handler.DeleteOverviewCard)
	r.Get("/timeseries-graphs", dr.handler.GetTimeseriesGraphs)
	r.Post("/timeseries-graphs", dr.handler.CreateTimeseriesGraph)
	r.Delete("/timeseries-graphs/{id}", dr.handler.DeleteTimeseriesGraph)
	r.Get("/top-cost-by-dimension-graphs", dr.handler.GetTopCostByDimensionGraphs)
	r.Post("/top-cost-by-dimension-graphs", dr.handler.CreateTopCostByDimensionGraph)
	r.Delete("/top-cost-by-dimension-graphs/{id}", dr.handler.DeleteTopCostByDimensionGraph)

	return r
}
