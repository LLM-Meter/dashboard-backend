package jobs

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// fakeAggregationRepo runs the hook with a nil transaction, as if events were aggregated.
type fakeAggregationRepo struct{}

func (fakeAggregationRepo) AggregateCustomer(_ context.Context, _ int64, onAggregated func(tx pgx.Tx) error) error {
	return onAggregated(nil)
}

type recordingListener struct {
	name  string
	err   error
	calls *[]string
}

func (l recordingListener) OnCustomerAggregated(_ context.Context, _ pgx.Tx, customerID int64) error {
	*l.calls = append(*l.calls, l.name)
	return l.err
}

func TestAggregationWorkerNotifiesListeners(t *testing.T) {
	job := &river.Job[AggregationArgs]{Args: AggregationArgs{CustomerID: 7}}

	var calls []string
	w := NewAggregationWorker(fakeAggregationRepo{},
		recordingListener{name: "first", calls: &calls},
		recordingListener{name: "second", calls: &calls})
	if err := w.Work(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if want := []string{"first", "second"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}

	calls = nil
	failure := errors.New("queue unavailable")
	w = NewAggregationWorker(fakeAggregationRepo{},
		recordingListener{name: "first", err: failure, calls: &calls},
		recordingListener{name: "second", calls: &calls})
	if err := w.Work(context.Background(), job); !errors.Is(err, failure) {
		t.Fatalf("err = %v, want %v", err, failure)
	}
	if want := []string{"first"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v (a failing listener stops the rest)", calls, want)
	}
}
