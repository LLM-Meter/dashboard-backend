package service

import (
	"context"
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
	// query all the custoners from aggregation_watermark table

}
