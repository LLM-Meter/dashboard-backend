package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/LLM-Meter/dashboard-backend/config"
	"github.com/LLM-Meter/dashboard-backend/database"
	"github.com/LLM-Meter/dashboard-backend/handler"
	appmiddleware "github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/LLM-Meter/dashboard-backend/service"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

func main() {
	cfg := config.GetConfig()

	dbPool := database.GetDatabase()
	if err := dbPool.Connect(context.Background(), &cfg.Database); err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer dbPool.Close()

	log.Println("Database connection established")

	riverClient, err := initializeRiver(dbPool.Pool)
	if err != nil {
		log.Fatalf("Failed to initialize River: %v", err)
	}

	customerRepo := repository.NewCustomerRepository(dbPool.Pool)
	usageEventRepo := repository.NewUsageEventRepository(dbPool.Pool)
	dashboardRepo := repository.NewDashboardRepository(dbPool.Pool)

	maintenanceConfig := service.MaintenanceConfig{
		UsageEventsRetentionMonths:    cfg.Maintenance.UsageEventsRetentionMonths,
		DailyCostRetentionMonths:      cfg.Maintenance.DailyCostRetentionMonths,
		PartitionsAheadCount:          cfg.Maintenance.PartitionsAheadCount,
		MaintenanceScheduleDayOfMonth: cfg.Maintenance.MaintenanceScheduleDayOfMonth,
		MaintenanceScheduleHour:       cfg.Maintenance.MaintenanceScheduleHour,
	}
	maintenanceService := service.NewMaintenanceService(dbPool.Pool, maintenanceConfig)

	jobCreatorInterval := time.Duration(cfg.JobCreator.IntervalMinutes) * time.Minute
	jobCreatorService := service.NewJobCreatorService(
		dbPool.Pool,
		riverClient,
		jobCreatorInterval,
		cfg.JobCreator.BatchSize,
		cfg.JobCreator.MaxBatches,
	)
	customerService := service.NewCustomerService(customerRepo)
	usageEventService := service.NewUsageEventService(usageEventRepo)
	dashboardService := service.NewDashboardService(dashboardRepo)

	authMiddleware := appmiddleware.NewAuthMiddleware(customerRepo)
	customerHandler := handler.NewCustomerHandler(customerService)
	usageEventHandler := handler.NewUsageEventHandler(usageEventService)
	dashboardHandler := handler.NewDashboardHandler(dashboardService)

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.Server.AllowedOrigins,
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
		r.Post("/customers/register", customerHandler.Register)

		r.Group(func(r chi.Router) {
			r.Use(authMiddleware.Authenticate)

			r.Get("/customers/me", customerHandler.GetMe)
			r.Put("/customers/me", customerHandler.Update)
			r.Post("/customers/regenerate-key", customerHandler.RegenerateAPIKey)

			r.Post("/usage-events", usageEventHandler.CreateEvent)
			r.Get("/dashboard/top-costs", dashboardHandler.GetTopCosts)
		})
	})

	server := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		Handler:      r,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := riverClient.Start(ctx); err != nil {
		log.Fatalf("Failed to start River: %v", err)
	}
	log.Println("River client started")

	maintenanceService.Start(ctx)
	jobCreatorService.Start(ctx)

	go func() {
		log.Printf("Server listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	jobCreatorService.Stop()
	maintenanceService.Stop()

	if err := riverClient.Stop(shutdownCtx); err != nil {
		log.Printf("River shutdown warning: %v", err)
	}
	log.Println("River stopped")

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("Server shutdown failed: %v", err)
	}

	log.Println("Server gracefully stopped.")
}

func initializeRiver(pool *pgxpool.Pool) (*river.Client[pgx.Tx], error) {
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create River migrator: %w", err)
	}

	ctx := context.Background()
	_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, &rivermigrate.MigrateOpts{})
	if err != nil {
		return nil, fmt.Errorf("failed to run River migrations: %w", err)
	}
	log.Println("River migrations completed")

	workers := river.NewWorkers()
	aggregationWorker := service.NewAggregationWorker(pool)
	river.AddWorker(workers, aggregationWorker)

	riverClient, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 10},
		},
		Workers: workers,
	})
	if err != nil {
		return nil, err
	}

	log.Println("River client initialized")

	return riverClient, nil
}
