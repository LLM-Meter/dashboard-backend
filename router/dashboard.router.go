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

	r.Get("/total-cost-timeseries", dr.handler.GetTotalCostTimeseries)
	r.Get("/models", dr.handler.GetLLMModels)
	r.Get("/unpriced-models", dr.handler.GetUnpricedModels)
	r.Get("/aggregators", dr.handler.GetAggregators)
	r.Get("/aggregators/{name}/values", dr.handler.GetAggregatorValues)
	r.Get("/widgets", dr.handler.GetWidgets)
	r.Post("/widgets", dr.handler.CreateWidget)
	r.Delete("/widgets/{id}", dr.handler.DeleteWidget)
	r.Get("/widgets/{id}/data", dr.handler.GetWidgetData)

	return r
}
