package router

import (
	"log/slog"
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/config"
	appmiddleware "github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

type Router struct {
	authRouter       *AuthRouter
	customerRouter   *CustomerRouter
	usageEventRouter *UsageEventRouter
	dashboardRouter  *DashboardRouter
	alertRouter      *AlertRouter
	adminRouter      *AdminRouter
	config           *config.Config
	logger           *slog.Logger
}

func NewRouter(
	authRouter *AuthRouter,
	customerRouter *CustomerRouter,
	usageEventRouter *UsageEventRouter,
	dashboardRouter *DashboardRouter,
	alertRouter *AlertRouter,
	adminRouter *AdminRouter,
	config *config.Config,
	logger *slog.Logger,
) *Router {
	return &Router{
		authRouter:       authRouter,
		customerRouter:   customerRouter,
		usageEventRouter: usageEventRouter,
		dashboardRouter:  dashboardRouter,
		alertRouter:      alertRouter,
		adminRouter:      adminRouter,
		config:           config,
		logger:           logger,
	}
}

func (router *Router) Setup() *chi.Mux {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(appmiddleware.RequestLogger(router.logger))
	r.Use(middleware.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   router.config.Server.AllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: false,
		MaxAge:           300,
	}))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"healthy"}`))
	})

	r.Route("/api/v1", func(r chi.Router) {
		// Usage events set their own, larger per-route limits for batch ingestion.
		r.Mount("/usage-events", router.usageEventRouter.Routes())

		r.Group(func(r chi.Router) {
			r.Use(appmiddleware.LimitBody(appmiddleware.DefaultMaxBodyBytes))
			r.Mount("/auth", router.authRouter.Routes())
			r.Mount("/customers", router.customerRouter.Routes())
			r.Mount("/dashboard", router.dashboardRouter.Routes())
			r.Mount("/alerts", router.alertRouter.Routes())
			r.Mount("/admin", router.adminRouter.Routes())
		})
	})

	return r
}
