package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type MaintenanceConfig struct {
	UsageEventsRetentionMonths    int
	DailyCostRetentionMonths      int
	PartitionsAheadCount          int
	MaintenanceScheduleDayOfMonth int
	MaintenanceScheduleHour       int
}

type MaintenanceService struct {
	db       *pgxpool.Pool
	config   MaintenanceConfig
	stopChan chan struct{}
	doneChan chan struct{}
}

type MaintenanceResult struct {
	Action    string
	Result    string
	Timestamp time.Time
}

func NewMaintenanceService(db *pgxpool.Pool, config MaintenanceConfig) *MaintenanceService {
	return &MaintenanceService{
		db:       db,
		config:   config,
		stopChan: make(chan struct{}),
		doneChan: make(chan struct{}),
	}
}

// Start begins the maintenance scheduler
func (s *MaintenanceService) Start(ctx context.Context) {
	go s.runScheduler(ctx)
}

// Stop gracefully stops the maintenance scheduler
func (s *MaintenanceService) Stop() {
	close(s.stopChan)
	<-s.doneChan
}

// runScheduler runs maintenance tasks on a schedule
func (s *MaintenanceService) runScheduler(ctx context.Context) {
	defer close(s.doneChan)

	// Check if maintenance is needed immediately on startup
	fmt.Println(" Checking if maintenance is needed on startup...")
	if s.checkAndRunIfNeeded(ctx) {
		fmt.Println(" Startup maintenance check completed")
	}

	// Calculate time until next maintenance
	nextRun := s.calculateNextMaintenanceTime()
	fmt.Printf(" Maintenance scheduler started. Next run: %s (day: %d, hour: %d)\n",
		nextRun.Format(time.RFC3339), s.config.MaintenanceScheduleDayOfMonth, s.config.MaintenanceScheduleHour)

	// Create timer for first run
	timer := time.NewTimer(time.Until(nextRun))
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Println(" Maintenance scheduler stopping (context canceled)")
			return
		case <-s.stopChan:
			fmt.Println(" Maintenance scheduler stopping (stop signal)")
			return
		case <-timer.C:
			// Run maintenance
			fmt.Printf(" Running scheduled maintenance at %s\n", time.Now().Format(time.RFC3339))

			results, err := s.RunMaintenance(ctx)
			if err != nil {
				fmt.Printf("ERROR: Maintenance failed: %v\n", err)
			} else {
				fmt.Println(" Maintenance completed successfully:")
				for _, result := range results {
					fmt.Printf("  - %s: %s\n", result.Action, result.Result)
				}
			}

			// Calculate next run and reset timer
			nextRun = s.calculateNextMaintenanceTime()
			fmt.Printf(" Next maintenance scheduled for: %s\n", nextRun.Format(time.RFC3339))
			timer.Reset(time.Until(nextRun))
		}
	}
}

// RunMaintenance executes the maintenance tasks immediately
func (s *MaintenanceService) RunMaintenance(ctx context.Context) ([]MaintenanceResult, error) {
	var results []MaintenanceResult

	// Maintenance for usage_events partitions
	usageEventsResults, err := s.maintainUsageEventsPartitions(ctx, s.config.UsageEventsRetentionMonths)
	if err != nil {
		return nil, fmt.Errorf("failed to maintain usage_events partitions: %w", err)
	}
	results = append(results, usageEventsResults...)

	// Maintenance for daily_cost_aggregations partitions
	dailyCostResults, err := s.maintainDailyCostAggregationsPartitions(ctx, s.config.DailyCostRetentionMonths)
	if err != nil {
		return nil, fmt.Errorf("failed to maintain daily_cost_aggregations partitions: %w", err)
	}
	results = append(results, dailyCostResults...)

	return results, nil
}

// maintainUsageEventsPartitions manages usage_events table partitions
func (s *MaintenanceService) maintainUsageEventsPartitions(ctx context.Context, retentionMonths int) ([]MaintenanceResult, error) {
	var results []MaintenanceResult

	// Get existing partitions
	existingPartitions, err := s.getTablePartitions(ctx, "usage_events")
	if err != nil {
		return nil, err
	}

	// Delete old partitions
	dropBeforeDate := time.Now().AddDate(0, -retentionMonths, 0)
	deletedCount := 0
	for _, partition := range existingPartitions {
		partitionDate, err := parsePartitionDate(partition)
		if err != nil {
			continue
		}

		if partitionDate.Before(dropBeforeDate) {
			if err := s.dropPartition(ctx, partition); err != nil {
				fmt.Printf("WARNING: Failed to drop partition %s: %v\n", partition, err)
				continue
			}
			deletedCount++
			fmt.Printf("Dropped old partition: %s\n", partition)
		}
	}

	if deletedCount > 0 {
		results = append(results, MaintenanceResult{
			Action:    "[usage_events] Drop Old Partitions",
			Result:    fmt.Sprintf("Dropped %d partitions older than %d months", deletedCount, retentionMonths),
			Timestamp: time.Now(),
		})
	} else {
		results = append(results, MaintenanceResult{
			Action:    "[usage_events] Drop Old Partitions",
			Result:    fmt.Sprintf("No old partitions to drop (retention: %d months)", retentionMonths),
			Timestamp: time.Now(),
		})
	}

	// Create future partitions
	currentMonth := time.Date(time.Now().Year(), time.Now().Month(), 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < 3; i++ {
		targetMonth := currentMonth.AddDate(0, i, 0)
		partitionName := fmt.Sprintf("usage_events_%s", targetMonth.Format("2006_01"))

		exists := false
		for _, p := range existingPartitions {
			if p == partitionName {
				exists = true
				break
			}
		}

		if !exists {
			if err := s.createUsageEventsPartition(ctx, targetMonth); err != nil {
				fmt.Printf("WARNING: Failed to create partition %s: %v\n", partitionName, err)
				continue
			}

			monthNames := []string{"Current", "Next", "Future"}
			monthName := "Month"
			if i < len(monthNames) {
				monthName = monthNames[i] + " Month"
			} else {
				monthName = fmt.Sprintf("Month +%d", i)
			}
			results = append(results, MaintenanceResult{
				Action:    fmt.Sprintf("[usage_events] Create %s Month", monthName),
				Result:    fmt.Sprintf("Created partition: %s", partitionName),
				Timestamp: time.Now(),
			})
		} else {
			monthNames := []string{"Current", "Next", "Future"}
			monthName := "Month"
			if i < len(monthNames) {
				monthName = monthNames[i] + " Month"
			} else {
				monthName = fmt.Sprintf("Month +%d", i)
			}
			results = append(results, MaintenanceResult{
				Action:    fmt.Sprintf("[usage_events] Create %s Month", monthName),
				Result:    fmt.Sprintf("Partition already exists: %s", partitionName),
				Timestamp: time.Now(),
			})
		}
	}

	return results, nil
}

// maintainDailyCostAggregationsPartitions manages daily_cost_aggregations table partitions
func (s *MaintenanceService) maintainDailyCostAggregationsPartitions(ctx context.Context, retentionMonths int) ([]MaintenanceResult, error) {
	var results []MaintenanceResult

	// Get existing partitions
	existingPartitions, err := s.getTablePartitions(ctx, "daily_cost_aggregations")
	if err != nil {
		return nil, err
	}

	// Delete old partitions
	dropBeforeDate := time.Now().AddDate(0, -retentionMonths, 0)
	deletedCount := 0
	for _, partition := range existingPartitions {
		partitionDate, err := parsePartitionDate(partition)
		if err != nil {
			continue
		}

		if partitionDate.Before(dropBeforeDate) {
			if err := s.dropPartition(ctx, partition); err != nil {
				fmt.Printf("WARNING: Failed to drop partition %s: %v\n", partition, err)
				continue
			}
			deletedCount++
			fmt.Printf("Dropped old partition: %s\n", partition)
		}
	}

	if deletedCount > 0 {
		results = append(results, MaintenanceResult{
			Action:    "[daily_cost_aggregations] Drop Old Partitions",
			Result:    fmt.Sprintf("Dropped %d partitions older than %d months", deletedCount, retentionMonths),
			Timestamp: time.Now(),
		})
	} else {
		results = append(results, MaintenanceResult{
			Action:    "[daily_cost_aggregations] Drop Old Partitions",
			Result:    fmt.Sprintf("No old partitions to drop (retention: %d months)", retentionMonths),
			Timestamp: time.Now(),
		})
	}

	// Create future partitions
	currentMonth := time.Date(time.Now().Year(), time.Now().Month(), 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < s.config.PartitionsAheadCount; i++ {
		targetMonth := currentMonth.AddDate(0, i, 0)
		partitionName := fmt.Sprintf("daily_cost_aggregations_%s", targetMonth.Format("2006_01"))

		exists := false
		for _, p := range existingPartitions {
			if p == partitionName {
				exists = true
				break
			}
		}

		if !exists {
			if err := s.createDailyCostAggregationsPartition(ctx, targetMonth); err != nil {
				fmt.Printf("WARNING: Failed to create partition %s: %v\n", partitionName, err)
				continue
			}

			monthNames := []string{"Current", "Next", "Future"}
			monthName := "Month"
			if i < len(monthNames) {
				monthName = monthNames[i] + " Month"
			} else {
				monthName = fmt.Sprintf("Month +%d", i)
			}
			results = append(results, MaintenanceResult{
				Action:    fmt.Sprintf("[daily_cost_aggregations] Create %s Month", monthName),
				Result:    fmt.Sprintf("Created partition: %s", partitionName),
				Timestamp: time.Now(),
			})
		} else {
			monthNames := []string{"Current", "Next", "Future"}
			monthName := "Month"
			if i < len(monthNames) {
				monthName = monthNames[i] + " Month"
			} else {
				monthName = fmt.Sprintf("Month +%d", i)
			}
			results = append(results, MaintenanceResult{
				Action:    fmt.Sprintf("[daily_cost_aggregations] Create %s Month", monthName),
				Result:    fmt.Sprintf("Partition already exists: %s", partitionName),
				Timestamp: time.Now(),
			})
		}
	}

	return results, nil
}

// getTablePartitions retrieves list of partitions for a table
func (s *MaintenanceService) getTablePartitions(ctx context.Context, tableName string) ([]string, error) {
	query := `
		SELECT tablename 
		FROM pg_tables 
		WHERE schemaname = 'public' 
		  AND tablename LIKE $1 
		ORDER BY tablename
	`

	rows, err := s.db.Query(ctx, query, tableName+"_%")
	if err != nil {
		return nil, fmt.Errorf("failed to query partitions: %w", err)
	}
	defer rows.Close()

	var partitions []string
	for rows.Next() {
		var partition string
		if err := rows.Scan(&partition); err != nil {
			return nil, fmt.Errorf("failed to scan partition name: %w", err)
		}
		partitions = append(partitions, partition)
	}

	return partitions, rows.Err()
}

// createUsageEventsPartition creates a new partition for usage_events
func (s *MaintenanceService) createUsageEventsPartition(ctx context.Context, targetMonth time.Time) error {
	partitionName := fmt.Sprintf("usage_events_%s", targetMonth.Format("2006_01"))
	startDate := targetMonth
	endDate := targetMonth.AddDate(0, 1, 0)

	// Create partition
	createQuery := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s PARTITION OF usage_events
		FOR VALUES FROM ('%s') TO ('%s')
	`, partitionName, startDate.Format("2006-01-02 15:04:05-07"), endDate.Format("2006-01-02 15:04:05-07"))

	if _, err := s.db.Exec(ctx, createQuery); err != nil {
		return fmt.Errorf("failed to create partition: %w", err)
	}

	// Create customer_id index
	customerIdxQuery := fmt.Sprintf(`
		CREATE INDEX IF NOT EXISTS %s ON %s(customer_id)
	`, partitionName+"_customer_idx", partitionName)

	if _, err := s.db.Exec(ctx, customerIdxQuery); err != nil {
		return fmt.Errorf("failed to create customer_id index: %w", err)
	}

	// Create aggregators GIN index
	aggIdxQuery := fmt.Sprintf(`
		CREATE INDEX IF NOT EXISTS %s ON %s USING GIN(aggregators jsonb_path_ops)
	`, partitionName+"_agg_idx", partitionName)

	if _, err := s.db.Exec(ctx, aggIdxQuery); err != nil {
		return fmt.Errorf("failed to create aggregators index: %w", err)
	}

	return nil
}

// createDailyCostAggregationsPartition creates a new partition for daily_cost_aggregations
func (s *MaintenanceService) createDailyCostAggregationsPartition(ctx context.Context, targetMonth time.Time) error {
	partitionName := fmt.Sprintf("daily_cost_aggregations_%s", targetMonth.Format("2006_01"))
	startDate := targetMonth.Format("2006-01-02")
	endDate := targetMonth.AddDate(0, 1, 0).Format("2006-01-02")

	// Create partition
	createQuery := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s PARTITION OF daily_cost_aggregations
		FOR VALUES FROM ('%s') TO ('%s')
	`, partitionName, startDate, endDate)

	if _, err := s.db.Exec(ctx, createQuery); err != nil {
		return fmt.Errorf("failed to create partition: %w", err)
	}

	// Create customer_id, date index
	custDateIdxQuery := fmt.Sprintf(`
		CREATE INDEX IF NOT EXISTS %s ON %s(customer_id, date)
	`, partitionName+"_cust_date_idx", partitionName)

	if _, err := s.db.Exec(ctx, custDateIdxQuery); err != nil {
		return fmt.Errorf("failed to create customer_date index: %w", err)
	}

	// Create aggregator_name index
	aggNameIdxQuery := fmt.Sprintf(`
		CREATE INDEX IF NOT EXISTS %s ON %s(aggregator_name)
	`, partitionName+"_agg_name_idx", partitionName)

	if _, err := s.db.Exec(ctx, aggNameIdxQuery); err != nil {
		return fmt.Errorf("failed to create aggregator_name index: %w", err)
	}

	return nil
}

// dropPartition drops a partition table
func (s *MaintenanceService) dropPartition(ctx context.Context, partitionName string) error {
	query := fmt.Sprintf("DROP TABLE IF EXISTS %s", partitionName)
	if _, err := s.db.Exec(ctx, query); err != nil {
		return fmt.Errorf("failed to drop partition: %w", err)
	}
	return nil
}

// parsePartitionDate extracts date from partition name
// Example: "usage_events_2025_06" -> June 2025
func parsePartitionDate(partitionName string) (time.Time, error) {
	parts := strings.Split(partitionName, "_")
	if len(parts) < 3 {
		return time.Time{}, fmt.Errorf("invalid partition name format")
	}

	yearStr := parts[len(parts)-2]
	monthStr := parts[len(parts)-1]

	dateStr := fmt.Sprintf("%s-%s-01", yearStr, monthStr)
	return time.Parse("2006-01-02", dateStr)
}

// CheckMaintenanceStatus checks if maintenance is needed

// GetPartitionStats returns statistics about processing state partitions
func (s *MaintenanceService) GetPartitionStats(ctx context.Context) ([]PartitionInfo, error) {
	query := `SELECT partition_name, row_count, size_mb, status FROM view_processing_state_partitions()`

	rows, err := s.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to get partition stats: %w", err)
	}
	defer rows.Close()

	var partitions []PartitionInfo
	for rows.Next() {
		var p PartitionInfo
		if err := rows.Scan(&p.Name, &p.RowCount, &p.SizeMB, &p.Status); err != nil {
			return nil, fmt.Errorf("failed to scan partition info: %w", err)
		}
		partitions = append(partitions, p)
	}

	return partitions, rows.Err()
}

// ReprocessEventsForAggregation marks events for reprocessing
func (s *MaintenanceService) ReprocessEventsForAggregation(ctx context.Context, aggregationName string, since time.Time) (string, error) {
	query := `SELECT reprocess_events_for_aggregation($1, $2)`

	var result string
	err := s.db.QueryRow(ctx, query, aggregationName, since).Scan(&result)
	if err != nil {
		return "", fmt.Errorf("failed to reprocess events: %w", err)
	}

	return result, nil
}

type PartitionInfo struct {
	Name     string  `json:"partition_name"`
	RowCount int64   `json:"row_count"`
	SizeMB   float64 `json:"size_mb"`
	Status   string  `json:"status"`
}

type ProcessingStats struct {
	AggregationName   string    `json:"aggregation_name"`
	EventsProcessed   int64     `json:"events_processed"`
	LastProcessedAt   time.Time `json:"last_processed_at"`
	HoursSinceLastRun float64   `json:"hours_since_last_run"`
}

// GetProcessingStats returns processing statistics
func (s *MaintenanceService) GetProcessingStats(ctx context.Context, lookbackHours int) ([]ProcessingStats, error) {
	query := `SELECT aggregation_name, events_processed, last_processed_at, hours_since_last_run 
	          FROM view_processing_stats($1)`

	rows, err := s.db.Query(ctx, query, lookbackHours)
	if err != nil {
		return nil, fmt.Errorf("failed to get processing stats: %w", err)
	}
	defer rows.Close()

	var stats []ProcessingStats
	for rows.Next() {
		var s ProcessingStats
		if err := rows.Scan(&s.AggregationName, &s.EventsProcessed, &s.LastProcessedAt, &s.HoursSinceLastRun); err != nil {
			return nil, fmt.Errorf("failed to scan processing stats: %w", err)
		}
		stats = append(stats, s)
	}

	return stats, rows.Err()
}

// checkAndRunIfNeeded checks if maintenance is overdue and runs it if needed
func (s *MaintenanceService) checkAndRunIfNeeded(ctx context.Context) bool {
	now := time.Now()
	if now.Day() == s.config.MaintenanceScheduleDayOfMonth && now.Hour() >= s.config.MaintenanceScheduleHour {
		fmt.Println("Scheduled maintenance day detected, running maintenance...")

		results, err := s.RunMaintenance(ctx)
		if err != nil {
			fmt.Printf("Startup maintenance failed: %v\n", err)
			return false
		}

		fmt.Println("Startup maintenance completed:")
		for _, result := range results {
			fmt.Printf("  - %s: %s\n", result.Action, result.Result)
		}
		return true
	}

	fmt.Println("Maintenance check: No action needed")
	return false
}

// calculateNextMaintenanceTime calculates when maintenance should run next
func (s *MaintenanceService) calculateNextMaintenanceTime() time.Time {
	now := time.Now()

	// Get first day of next month at configured hour
	year := now.Year()
	month := now.Month() + 1

	// Handle year rollover
	if month > 12 {
		month = 1
		year++
	}

	nextRun := time.Date(year, month, s.config.MaintenanceScheduleDayOfMonth, s.config.MaintenanceScheduleHour, 0, 0, 0, now.Location())

	return nextRun
}
