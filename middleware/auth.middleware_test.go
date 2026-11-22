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

	"github.com/LLM-Meter/dashboard-backend/auth"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type fakeCustomerRepo struct {
	repository.CustomerRepository
	customers map[string]*models.Customer
	byID      map[int64]*models.Customer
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

func (f *fakeCustomerRepo) FindByID(_ context.Context, id int64) (*models.Customer, error) {
	if f.findErr != nil {
		return nil, f.findErr
	}
	if c, ok := f.byID[id]; ok {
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
	active := &models.Customer{ID: 1, IsActive: true}
	inactive := &models.Customer{ID: 2, IsActive: false}
	return &fakeCustomerRepo{
		customers: map[string]*models.Customer{"good": active, "inactive": inactive},
		byID:      map[int64]*models.Customer{1: active, 2: inactive},
		updated:   make(chan struct{}, 10),
	}
}

var testTokens = auth.NewTokenIssuer("test-secret", time.Hour)

func newTestMiddleware(repo *fakeCustomerRepo) *AuthMiddleware {
	return NewAuthMiddleware(repo, testTokens)
}

func serve(mw func(http.Handler) http.Handler, header string) *httptest.ResponseRecorder {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if CustomerID(r.Context()) == 0 {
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
	mw(ok).ServeHTTP(rec, req)
	return rec
}

func assertErrorBody(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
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
}

func token(t *testing.T, id int64) string {
	t.Helper()
	tok, _, err := testTokens.Issue(id)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestRequireAPIKeyResponses(t *testing.T) {
	tests := []struct {
		name    string
		header  string
		findErr error
		want    int
	}{
		{"missing header", "", nil, http.StatusUnauthorized},
		{"no bearer prefix", "good", nil, http.StatusUnauthorized},
		{"empty bearer", "Bearer ", nil, http.StatusUnauthorized},
		{"unknown key", "Bearer nope", nil, http.StatusUnauthorized},
		{"session token is not an api key", "Bearer " + token(t, 1), nil, http.StatusUnauthorized},
		{"inactive", "Bearer inactive", nil, http.StatusForbidden},
		{"db failure", "Bearer good", errors.New("connection refused"), http.StatusInternalServerError},
		{"valid", "Bearer good", nil, http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			repo.findErr = tt.findErr
			rec := serve(newTestMiddleware(repo).RequireAPIKey, tt.header)
			if rec.Code != tt.want {
				t.Fatalf("got %d, want %d", rec.Code, tt.want)
			}
			if tt.want != http.StatusNoContent {
				assertErrorBody(t, rec)
			}
		})
	}
}

func TestRequireSessionResponses(t *testing.T) {
	tests := []struct {
		name    string
		header  string
		findErr error
		want    int
	}{
		{"missing header", "", nil, http.StatusUnauthorized},
		{"no bearer prefix", token(t, 1), nil, http.StatusUnauthorized},
		{"api key is not a session", "Bearer good", nil, http.StatusUnauthorized},
		{"wrong secret", "Bearer " + func() string {
			tok, _, _ := auth.NewTokenIssuer("other", time.Hour).Issue(1)
			return tok
		}(), nil, http.StatusUnauthorized},
		{"deleted customer", "Bearer " + token(t, 99), nil, http.StatusUnauthorized},
		{"inactive", "Bearer " + token(t, 2), nil, http.StatusForbidden},
		{"db failure", "Bearer " + token(t, 1), errors.New("connection refused"), http.StatusInternalServerError},
		{"valid", "Bearer " + token(t, 1), nil, http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			repo.findErr = tt.findErr
			rec := serve(newTestMiddleware(repo).RequireSession, tt.header)
			if rec.Code != tt.want {
				t.Fatalf("got %d, want %d", rec.Code, tt.want)
			}
			if tt.want != http.StatusNoContent {
				assertErrorBody(t, rec)
			}
		})
	}
}

func TestRequireSessionDoesNotTouchLastUsedAt(t *testing.T) {
	repo := newFakeRepo()
	if rec := serve(newTestMiddleware(repo).RequireSession, "Bearer "+token(t, 1)); rec.Code != http.StatusNoContent {
		t.Fatalf("got %d", rec.Code)
	}
	select {
	case <-repo.updated:
		t.Fatal("session auth must not update the API key's last_used_at")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRequireAPIKeyThrottlesLastUsedAt(t *testing.T) {
	repo := newFakeRepo()
	m := newTestMiddleware(repo)

	for i := 0; i < 5; i++ {
		if rec := serve(m.RequireAPIKey, "Bearer good"); rec.Code != http.StatusNoContent {
			t.Fatalf("request %d: got %d", i, rec.Code)
		}
	}
	waitForUpdate(t, repo)

	m.lastUsedWrites.Store(int64(1), time.Now().Add(-2*lastUsedWriteInterval))
	serve(m.RequireAPIKey, "Bearer good")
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

func TestCustomerIDPanicsWithoutAuth(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	CustomerID(context.Background())
}

func waitForUpdate(t *testing.T, repo *fakeCustomerRepo) {
	t.Helper()
	select {
	case <-repo.updated:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for last_used_at write")
	}
}
