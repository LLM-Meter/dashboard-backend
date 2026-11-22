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

	"github.com/LLM-Meter/dashboard-backend/auth"
	"github.com/LLM-Meter/dashboard-backend/config"
	"github.com/LLM-Meter/dashboard-backend/database"
	"github.com/LLM-Meter/dashboard-backend/handler"
	appmiddleware "github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/LLM-Meter/dashboard-backend/router"
	"github.com/LLM-Meter/dashboard-backend/service"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

func main() {
	cfg := config.GetConfig()
	if len(cfg.Server.JWTSecret) < 32 {
		log.Fatal("JWT_SECRET must be set to at least 32 characters")
	}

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
	aggregatorRepo := repository.NewAggregatorRepository(dbPool.Pool)
	llmModelRepo := repository.NewLLMModelRepository(dbPool.Pool)
	aggregationWatermarkRepo := repository.NewAggregationWatermarkRepository(dbPool.Pool)
	overviewCardRepo := repository.NewOverviewCardRepository(dbPool.Pool)
	timeseriesGraphRepo := repository.NewTimeseriesGraphRepository(dbPool.Pool)
	topCostByDimensionGraphRepo := repository.NewTopCostByDimensionGraphRepository(dbPool.Pool)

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
		aggregationWatermarkRepo,
	)
	customerService := service.NewCustomerService(customerRepo)
	pricingService := service.NewPricingService(llmModelRepo)
	usageEventService := service.NewUsageEventService(usageEventRepo, aggregatorRepo, pricingService)
	dashboardService := service.NewDashboardService(dbPool.Pool, aggregatorRepo, llmModelRepo, overviewCardRepo, timeseriesGraphRepo, topCostByDimensionGraphRepo, usageEventRepo)

	tokenIssuer := auth.NewTokenIssuer(cfg.Server.JWTSecret, time.Duration(cfg.Server.JWTTTLHours)*time.Hour)
	authMiddleware := appmiddleware.NewAuthMiddleware(customerRepo, tokenIssuer)
	adminMiddleware := appmiddleware.NewAdminMiddleware(cfg.Server.AdminAPIKey)
	authHandler := handler.NewAuthHandler(customerService, tokenIssuer)
	customerHandler := handler.NewCustomerHandler(customerService)
	usageEventHandler := handler.NewUsageEventHandler(usageEventService)
	dashboardHandler := handler.NewDashboardHandler(dashboardService)
	adminHandler := handler.NewAdminHandler(llmModelRepo, pricingService)

	authRouter := router.NewAuthRouter(authHandler)
	customerRouter := router.NewCustomerRouter(customerHandler, authMiddleware)
	usageEventRouter := router.NewUsageEventRouter(usageEventHandler, authMiddleware)
	dashboardRouter := router.NewDashboardRouter(dashboardHandler, authMiddleware)
	adminRouter := router.NewAdminRouter(adminHandler, adminMiddleware)

	appRouter := router.NewRouter(authRouter, customerRouter, usageEventRouter, dashboardRouter, adminRouter, cfg)
	r := appRouter.Setup()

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
