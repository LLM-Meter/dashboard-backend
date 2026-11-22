package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/LLM-Meter/dashboard-backend/auth"
	"github.com/LLM-Meter/dashboard-backend/config"
	"github.com/LLM-Meter/dashboard-backend/database"
	"github.com/LLM-Meter/dashboard-backend/handler"
	"github.com/LLM-Meter/dashboard-backend/jobs"
	"github.com/LLM-Meter/dashboard-backend/logging"
	appmiddleware "github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/LLM-Meter/dashboard-backend/router"
	"github.com/LLM-Meter/dashboard-backend/service"
)

func main() {
	cfg := config.GetConfig()
	logger := logging.New(cfg.Server.LogFormat, cfg.Server.LogLevel)
	slog.SetDefault(logger)

	if err := run(cfg, logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config, logger *slog.Logger) error {
	if len(cfg.Server.JWTSecret) < 32 {
		return errors.New("JWT_SECRET must be set to at least 32 characters")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dbPool := database.GetDatabase()
	if err := dbPool.Connect(ctx, &cfg.Database); err != nil {
		return err
	}
	defer dbPool.Close()
	logger.Info("database connection established")
	pool := dbPool.Pool

	customerRepo := repository.NewCustomerRepository(pool)
	usageEventRepo := repository.NewUsageEventRepository(pool)
	aggregatorRepo := repository.NewAggregatorRepository(pool)
	llmModelRepo := repository.NewLLMModelRepository(pool)
	aggregationWatermarkRepo := repository.NewAggregationWatermarkRepository(pool)
	dashboardWidgetRepo := repository.NewDashboardWidgetRepository(pool)
	costQueryRepo := repository.NewCostQueryRepository(pool)
	aggregationRepo := repository.NewAggregationRepository(pool)
	partitionRepo := repository.NewPartitionRepository(pool)
	alertRuleRepo := repository.NewAlertRuleRepository(pool)
	alertRepo := repository.NewAlertRepository(pool)

	customerService := service.NewCustomerService(customerRepo)
	pricingService := service.NewPricingService(llmModelRepo)
	usageEventService := service.NewUsageEventService(usageEventRepo, aggregatorRepo, pricingService)
	widgets := service.NewWidgetStrategyRegistry(
		service.NewProviderCardStrategy(costQueryRepo),
		service.NewDimensionCardStrategy(costQueryRepo),
		service.NewTotalCostTimeseriesStrategy(costQueryRepo),
		service.NewDimensionTimeseriesStrategy(costQueryRepo, aggregatorRepo),
		service.NewTopCostByDimensionStrategy(costQueryRepo, aggregatorRepo),
	)
	dashboardService := service.NewDashboardService(widgets, dashboardWidgetRepo, aggregatorRepo, llmModelRepo, usageEventRepo)
	alertRuleStrategies := service.NewAlertRuleStrategyRegistry(
		service.NewBudgetPercentAlertStrategy(costQueryRepo),
		service.NewSpendAmountAlertStrategy(costQueryRepo),
		service.NewCostSpikeAlertStrategy(costQueryRepo),
	)
	alertService := service.NewAlertService(alertRuleStrategies, alertRuleRepo, alertRepo, aggregatorRepo)
	llmModelAdminService := service.NewLLMModelAdminService(llmModelRepo, pricingService)
	maintenanceService := service.NewPartitionMaintenanceService(partitionRepo, service.MaintenanceConfig{
		UsageEventsRetentionMonths: cfg.Maintenance.UsageEventsRetentionMonths,
		DailyCostRetentionMonths:   cfg.Maintenance.DailyCostRetentionMonths,
		PartitionsAheadCount:       cfg.Maintenance.PartitionsAheadCount,
	})

	aggregationInterval := time.Duration(cfg.JobCreator.IntervalMinutes) * time.Minute
	riverClient, err := jobs.NewClient(ctx, pool, jobs.Workers{
		Aggregation:          jobs.NewAggregationWorker(aggregationRepo, jobs.NewAlertEvaluationListener(aggregationInterval)),
		AggregationFanout:    jobs.NewAggregationFanoutWorker(aggregationWatermarkRepo, aggregationInterval),
		PartitionMaintenance: jobs.NewPartitionMaintenanceWorker(maintenanceService),
		AlertEvaluation:      jobs.NewAlertEvaluationWorker(alertService),
		AlertPeriodRollover:  jobs.NewAlertPeriodRolloverWorker(alertService),
	}, jobs.Config{
		AggregationInterval: aggregationInterval,
		MaintenanceSchedule: jobs.MonthlySchedule{
			Day:  cfg.Maintenance.MaintenanceScheduleDayOfMonth,
			Hour: cfg.Maintenance.MaintenanceScheduleHour,
		},
		Logger: logger,
	})
	if err != nil {
		return err
	}

	tokenIssuer := auth.NewTokenIssuer(cfg.Server.JWTSecret, time.Duration(cfg.Server.JWTTTLHours)*time.Hour)
	authMiddleware := appmiddleware.NewAuthMiddleware(customerRepo, tokenIssuer)
	adminMiddleware := appmiddleware.NewAdminMiddleware(cfg.Server.AdminAPIKey)

	appRouter := router.NewRouter(
		router.NewAuthRouter(handler.NewAuthHandler(customerService, tokenIssuer)),
		router.NewCustomerRouter(handler.NewCustomerHandler(customerService), authMiddleware),
		router.NewUsageEventRouter(handler.NewUsageEventHandler(usageEventService), authMiddleware),
		router.NewDashboardRouter(handler.NewDashboardHandler(dashboardService), authMiddleware),
		router.NewAlertRouter(handler.NewAlertHandler(alertService), authMiddleware),
		router.NewAdminRouter(handler.NewAdminHandler(llmModelAdminService), adminMiddleware),
		cfg,
		logger,
	)

	server := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		Handler:      appRouter.Setup(),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
		ErrorLog:     slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	if err := riverClient.Start(ctx); err != nil {
		return err
	}
	logger.Info("river client started", "aggregation_interval", aggregationInterval)

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("server listening", "addr", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-serverErr:
		logger.Error("server failed", "error", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.Server.ShutdownTimeout)*time.Second)
	defer cancel()

	// Stop accepting requests first so in-flight ones finish, then drain background jobs.
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Warn("server shutdown", "error", err)
	}
	logger.Info("server stopped")

	if err := riverClient.Stop(shutdownCtx); err != nil {
		logger.Warn("river shutdown", "error", err)
	}
	logger.Info("river stopped")
	return nil
}
