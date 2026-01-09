package service

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

type JobCreatorService struct {
	db          *pgxpool.Pool
	riverClient *river.Client[pgx.Tx]
	interval    time.Duration
	batchSize   int
	maxBatches  int
	ticker      *time.Ticker
	cancelCtx   context.CancelFunc
	running     bool
}

func NewJobCreatorService(db *pgxpool.Pool, riverClient *river.Client[pgx.Tx], interval time.Duration, batchSize int, maxBatches int) *JobCreatorService {
	return &JobCreatorService{
		db:          db,
		riverClient: riverClient,
		interval:    interval,
		batchSize:   batchSize,
		maxBatches:  maxBatches,
	}
}

func (s *JobCreatorService) Start(parentCtx context.Context) {
	if s.running {
		log.Println("Job creator already running.")
		return
	}

	ctx, cancel := context.WithCancel(parentCtx)
	s.cancelCtx = cancel
	s.running = true

	log.Println("Running initial job creation...")
	s.createJobs(ctx)

	s.ticker = time.NewTicker(s.interval)
	go s.run(ctx)

	log.Printf("Job creator started (runs every %v, batch size: %d)\n", s.interval, s.batchSize)
}

func (s *JobCreatorService) Stop() {
	if !s.running {
		return
	}
	log.Println("Stopping job creator...")
	s.cancelCtx()
	if s.ticker != nil {
		s.ticker.Stop()
	}
	s.running = false
	log.Println("Job creator stopped.")
}

func (s *JobCreatorService) run(ctx context.Context) {
	for {
		select {
		case <-s.ticker.C:
			log.Println("Scheduled job creation triggered...")
			s.createJobs(ctx)
		case <-ctx.Done():
			log.Println("Job creator context cancelled.")
			return
		}
	}
}

func (s *JobCreatorService) createJobs(ctx context.Context) {
	aggregationType := "daily_cost_aggregations"

	// Get (customer, aggregator) combinations with unprocessed events
	combos, err := s.findCustomerAggregatorCombos(ctx, aggregationType)
	if err != nil {
		log.Printf("Failed to find customer/aggregator combos: %v", err)
		return
	}

	if len(combos) == 0 {
		log.Println("No unprocessed events found")
		return
	}

	log.Printf("Found %d customer/aggregator combinations to process", len(combos))

	jobsCreated := 0
	totalEvents := 0

	for _, combo := range combos {
		eventIDs, err := s.findUnprocessedEventsForCombo(ctx, aggregationType, combo.CustomerID, combo.AggregatorName)
		if err != nil {
			log.Printf("Failed to find events for customer %d, aggregator %s: %v", combo.CustomerID, combo.AggregatorName, err)
			continue
		}

		if len(eventIDs) == 0 {
			continue
		}

		// Create jobs in batches
		batches := s.batchEventIDs(eventIDs)
		for i, batch := range batches {
			if jobsCreated >= s.maxBatches {
				log.Printf("Reached max batches limit (%d), stopping", s.maxBatches)
				break
			}

			_, err := s.riverClient.Insert(ctx, AggregationJobArgs{
				EventIDs:        batch,
				AggregationType: aggregationType,
				CustomerID:      combo.CustomerID,
				AggregatorName:  combo.AggregatorName,
				BatchNumber:     i + 1,
			}, nil)
			if err != nil {
				log.Printf("Failed to create job: %v", err)
				continue
			}
			jobsCreated++
			totalEvents += len(batch)
		}
	}

	log.Printf("Created %d jobs for %d events across %d customer/aggregator combinations",
		jobsCreated, totalEvents, len(combos))
}

type CustomerAggregatorCombo struct {
	CustomerID     int64
	AggregatorName string
}

func (s *JobCreatorService) findCustomerAggregatorCombos(ctx context.Context, aggregationType string) ([]CustomerAggregatorCombo, error) {
	query := `
		WITH recent_event_combos AS (
			SELECT DISTINCT
				e.customer_id,
				agg.key AS aggregator_name
			FROM usage_events e
			CROSS JOIN LATERAL jsonb_each_text(e.aggregators) AS agg(key, value)
			WHERE e.timestamp > NOW() - INTERVAL '7 days'
		)
		SELECT 
			rec.customer_id,
			rec.aggregator_name
		FROM recent_event_combos rec
		WHERE EXISTS (
			SELECT 1 FROM usage_events e
			CROSS JOIN LATERAL jsonb_each_text(e.aggregators) AS agg(key, value)
			WHERE e.customer_id = rec.customer_id
			  AND agg.key = rec.aggregator_name
			  AND e.timestamp > COALESCE(
				  (SELECT last_processed_at FROM aggregation_watermark
				   WHERE customer_id = rec.customer_id
					 AND aggregator_name = rec.aggregator_name
					 AND aggregation_name = $1),
				  '1970-01-01'::TIMESTAMPTZ
			  )
			LIMIT 1
		)
		ORDER BY rec.customer_id, rec.aggregator_name
	`

	rows, err := s.db.Query(ctx, query, aggregationType)
	if err != nil {
		return nil, fmt.Errorf("failed to query customer/aggregator combos: %w", err)
	}
	defer rows.Close()

	var combos []CustomerAggregatorCombo
	for rows.Next() {
		var combo CustomerAggregatorCombo
		if err := rows.Scan(&combo.CustomerID, &combo.AggregatorName); err != nil {
			return nil, fmt.Errorf("failed to scan combo: %w", err)
		}
		combos = append(combos, combo)
	}

	return combos, rows.Err()
}

func (s *JobCreatorService) findUnprocessedEventsForCombo(ctx context.Context, aggregationType string, customerID int64, aggregatorName string) ([]int64, error) {
	query := `
		SELECT e.id
		FROM usage_events e
		WHERE e.customer_id = $1
		  AND e.aggregators ? $2
		  AND e.timestamp > COALESCE(
			  (SELECT last_processed_at FROM aggregation_watermark
			   WHERE customer_id = $1
				 AND aggregator_name = $2
				 AND aggregation_name = $3),
			  '1970-01-01'::TIMESTAMPTZ
		  )
		ORDER BY e.timestamp, e.id
		LIMIT $4
	`

	limit := s.batchSize * s.maxBatches
	rows, err := s.db.Query(ctx, query, customerID, aggregatorName, aggregationType, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query events: %w", err)
	}
	defer rows.Close()

	var eventIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan event ID: %w", err)
		}
		eventIDs = append(eventIDs, id)
	}

	return eventIDs, rows.Err()
}

func (s *JobCreatorService) batchEventIDs(eventIDs []int64) [][]int64 {
	var batches [][]int64
	for i := 0; i < len(eventIDs); i += s.batchSize {
		end := i + s.batchSize
		if end > len(eventIDs) {
			end = len(eventIDs)
		}
		batches = append(batches, eventIDs[i:end])
	}
	return batches
}

func (s *JobCreatorService) GetUnprocessedCount(ctx context.Context, aggregationType string) (int64, error) {
	query := `
		SELECT COUNT(DISTINCT (e.customer_id, agg.key))
		FROM usage_events e
		CROSS JOIN LATERAL jsonb_each_text(e.aggregators) AS agg(key, value)
		WHERE e.timestamp > COALESCE(
			(SELECT last_processed_at FROM aggregation_watermark w
			 WHERE w.customer_id = e.customer_id
			   AND w.aggregator_name = agg.key
			   AND w.aggregation_name = $1),
			'1970-01-01'::TIMESTAMPTZ
		)
	`
	var count int64
	err := s.db.QueryRow(ctx, query, aggregationType).Scan(&count)
	return count, err
}
