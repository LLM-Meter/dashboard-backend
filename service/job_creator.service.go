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

	combosWithEvents, err := s.findUnprocessedEventsForAllCombos(ctx, aggregationType)
	if err != nil {
		log.Printf("Failed to find unprocessed events: %v", err)
		return
	}

	if len(combosWithEvents) == 0 {
		log.Println("No unprocessed events found")
		return
	}

	log.Printf("Found %d customer/aggregator combinations to process", len(combosWithEvents))

	jobsCreated := 0
	totalEvents := 0

	for _, combo := range combosWithEvents {
		if len(combo.EventIDs) == 0 {
			continue
		}

		// Create jobs in batches
		batches := s.batchEventIDs(combo.EventIDs)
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
		jobsCreated, totalEvents, len(combosWithEvents))
}

type CustomerAggregatorCombo struct {
	CustomerID     int64
	AggregatorName string
}

type ComboWithEvents struct {
	CustomerID     int64
	AggregatorName string
	EventIDs       []int64
}

func (s *JobCreatorService) findUnprocessedEventsForAllCombos(ctx context.Context, aggregationType string) ([]ComboWithEvents, error) {
	limit := s.batchSize * s.maxBatches
	query := `
		WITH recent_event_combos AS (
			SELECT DISTINCT
				e.customer_id,
				agg.key AS aggregator_name
			FROM usage_events e
			CROSS JOIN LATERAL jsonb_each_text(e.aggregators) AS agg(key, value)
			WHERE e.timestamp > NOW() - INTERVAL '7 days'
		),
		unprocessed_events AS (
			SELECT 
				e.id,
				e.customer_id,
				agg.key AS aggregator_name,
				e.timestamp,
				ROW_NUMBER() OVER (
					PARTITION BY e.customer_id, agg.key 
					ORDER BY e.timestamp, e.id
				) as rn
			FROM usage_events e
			CROSS JOIN LATERAL jsonb_each_text(e.aggregators) AS agg(key, value)
			INNER JOIN recent_event_combos rec 
				ON e.customer_id = rec.customer_id 
				AND agg.key = rec.aggregator_name
			WHERE e.timestamp > COALESCE(
				(SELECT last_processed_at FROM aggregation_watermark
				 WHERE customer_id = e.customer_id
				   AND aggregator_name = agg.key
				   AND aggregation_name = $1),
				'1970-01-01'::TIMESTAMPTZ
			)
		)
		SELECT 
			customer_id,
			aggregator_name,
			array_agg(id ORDER BY timestamp, id) as event_ids
		FROM unprocessed_events
		WHERE rn <= $2
		GROUP BY customer_id, aggregator_name
		ORDER BY customer_id, aggregator_name
	`

	rows, err := s.db.Query(ctx, query, aggregationType, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query unprocessed events: %w", err)
	}
	defer rows.Close()

	var combosWithEvents []ComboWithEvents
	for rows.Next() {
		var combo ComboWithEvents
		var eventIDs []int64
		if err := rows.Scan(&combo.CustomerID, &combo.AggregatorName, &eventIDs); err != nil {
			return nil, fmt.Errorf("failed to scan combo with events: %w", err)
		}
		combo.EventIDs = eventIDs
		combosWithEvents = append(combosWithEvents, combo)
	}

	return combosWithEvents, rows.Err()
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
