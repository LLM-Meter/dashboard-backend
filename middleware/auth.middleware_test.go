package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type fakeCustomerRepo struct {
	repository.CustomerRepository
	customers map[string]*models.Customer
	findErr   error

	mu          sync.Mutex
	lastUsedIDs []int64
	updated     chan struct{}
}

func (f *fakeCustomerRepo) FindByAPIKey(_ context.Context, apiKey string) (*models.Customer, error) {
	if f.findErr != nil {
		return nil, f.findErr
	}
	if c, ok := f.customers[apiKey]; ok {
		return c, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeCustomerRepo) UpdateLastUsedAt(_ context.Context, id int64) error {
	f.mu.Lock()
	f.lastUsedIDs = append(f.lastUsedIDs, id)
	f.mu.Unlock()
	f.updated <- struct{}{}
	return nil
}

func newFakeRepo() *fakeCustomerRepo {
	return &fakeCustomerRepo{
		customers: map[string]*models.Customer{
			"good":     {ID: 1, IsActive: true},
			"inactive": {ID: 2, IsActive: false},
		},
		updated: make(chan struct{}, 10),
	}
}

func serve(m *AuthMiddleware, header string) *httptest.ResponseRecorder {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, _ := GetCustomerID(r.Context()); id == 0 {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/models", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	rec := httptest.NewRecorder()
	m.Authenticate(ok).ServeHTTP(rec, req)
	return rec
}

func TestAuthenticateResponses(t *testing.T) {
	tests := []struct {
		name    string
		header  string
		findErr error
		want    int
	}{
		{"missing header", "", nil, http.StatusUnauthorized},
		{"no bearer prefix", "good", nil, http.StatusUnauthorized},
		{"unknown key", "Bearer nope", nil, http.StatusUnauthorized},
		{"inactive", "Bearer inactive", nil, http.StatusForbidden},
		{"db failure", "Bearer good", errors.New("connection refused"), http.StatusInternalServerError},
		{"valid", "Bearer good", nil, http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			repo.findErr = tt.findErr
			rec := serve(NewAuthMiddleware(repo), tt.header)
			if rec.Code != tt.want {
				t.Fatalf("got %d, want %d", rec.Code, tt.want)
			}
			if tt.want == http.StatusNoContent {
				return
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
			var body struct {
				Success *bool  `json:"success"`
				Error   string `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("body %q: %v", rec.Body.String(), err)
			}
			if body.Success == nil || *body.Success || body.Error == "" {
				t.Errorf("body = %s, want {success:false, error:...}", rec.Body.String())
			}
		})
	}
}

func TestAuthenticateThrottlesLastUsedAt(t *testing.T) {
	repo := newFakeRepo()
	m := NewAuthMiddleware(repo)

	for i := 0; i < 5; i++ {
		if rec := serve(m, "Bearer good"); rec.Code != http.StatusNoContent {
			t.Fatalf("request %d: got %d", i, rec.Code)
		}
	}
	waitForUpdate(t, repo)

	m.lastUsedWrites.Store(int64(1), time.Now().Add(-2*lastUsedWriteInterval))
	serve(m, "Bearer good")
	waitForUpdate(t, repo)

	select {
	case <-repo.updated:
		t.Fatal("unexpected extra last_used_at write")
	case <-time.After(50 * time.Millisecond):
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if len(repo.lastUsedIDs) != 2 {
		t.Fatalf("last_used_at written %d times, want 2", len(repo.lastUsedIDs))
	}
}

func waitForUpdate(t *testing.T, repo *fakeCustomerRepo) {
	t.Helper()
	select {
	case <-repo.updated:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for last_used_at write")
	}
}
