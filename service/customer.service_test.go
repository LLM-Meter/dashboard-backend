package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"golang.org/x/crypto/bcrypt"
)

type fakeCustomerRepo struct {
	repository.CustomerRepository
	byEmail   map[string]*models.Customer
	findErr   error
	createErr error
	created   *models.Customer

	keyErr     error
	gotKeyHash string
	gotPrefix  string
}

func (f *fakeCustomerRepo) FindByEmail(_ context.Context, email string) (*models.Customer, error) {
	if f.findErr != nil {
		return nil, f.findErr
	}
	if c, ok := f.byEmail[email]; ok {
		return c, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeCustomerRepo) CreateWithWatermark(_ context.Context, c *models.Customer) error {
	if f.createErr != nil {
		return f.createErr
	}
	c.ID = 7
	f.created = c
	return nil
}

func (f *fakeCustomerRepo) CreateAPIKey(_ context.Context, _ int64, hash, prefix string) (time.Time, error) {
	f.gotKeyHash, f.gotPrefix = hash, prefix
	return time.Now(), f.keyErr
}

func (f *fakeCustomerRepo) RotateAPIKey(_ context.Context, _ int64, hash, prefix string) (time.Time, error) {
	f.gotKeyHash, f.gotPrefix = hash, prefix
	return time.Now(), f.keyErr
}

func mustHash(t *testing.T, password string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return string(h)
}

func TestRegister(t *testing.T) {
	t.Run("existing email, any case", func(t *testing.T) {
		repo := &fakeCustomerRepo{byEmail: map[string]*models.Customer{"a@b.c": {ID: 1}}}
		_, err := NewCustomerService(repo).Register(context.Background(), &models.Customer{Email: " A@B.c "}, "password1")
		if !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("err = %v, want ErrEmailTaken", err)
		}
	})

	t.Run("unique violation race", func(t *testing.T) {
		repo := &fakeCustomerRepo{createErr: repository.ErrConflict}
		_, err := NewCustomerService(repo).Register(context.Background(), &models.Customer{Email: "a@b.c"}, "password1")
		if !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("err = %v, want ErrEmailTaken", err)
		}
	})

	t.Run("lookup failure", func(t *testing.T) {
		repo := &fakeCustomerRepo{findErr: errors.New("db down")}
		_, err := NewCustomerService(repo).Register(context.Background(), &models.Customer{Email: "a@b.c"}, "password1")
		if err == nil || errors.Is(err, ErrEmailTaken) {
			t.Fatalf("err = %v, want internal error", err)
		}
	})

	t.Run("success stores bcrypt hash and normalized email, no api key", func(t *testing.T) {
		repo := &fakeCustomerRepo{}
		got, err := NewCustomerService(repo).Register(context.Background(), &models.Customer{Email: "Me@Example.COM"}, "password1")
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != 7 || !got.IsActive || got.Email != "me@example.com" {
			t.Errorf("customer = %+v", got)
		}
		if bcrypt.CompareHashAndPassword([]byte(repo.created.PasswordHash), []byte("password1")) != nil {
			t.Error("stored password hash does not match the password")
		}
		if repo.created.APIKeyHash.Valid {
			t.Error("registration must not create an API key")
		}
	})
}

func TestLogin(t *testing.T) {
	repo := &fakeCustomerRepo{byEmail: map[string]*models.Customer{
		"me@example.com":  {ID: 1, IsActive: true, PasswordHash: mustHash(t, "password1")},
		"off@example.com": {ID: 2, IsActive: false, PasswordHash: mustHash(t, "password1")},
	}}
	svc := NewCustomerService(repo)

	tests := []struct {
		name, email, password string
		wantErr               error
	}{
		{"valid", "me@example.com", "password1", nil},
		{"email case and spaces ignored", "  ME@example.com ", "password1", nil},
		{"wrong password", "me@example.com", "password2", ErrInvalidCredentials},
		{"unknown email", "nobody@example.com", "password1", ErrInvalidCredentials},
		{"inactive", "off@example.com", "password1", ErrAccountInactive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := svc.Login(context.Background(), tt.email, tt.password)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && c.ID != 1 {
				t.Errorf("customer = %+v", c)
			}
		})
	}
}

func TestAPIKeys(t *testing.T) {
	ctx := context.Background()

	t.Run("create stores digest and prefix", func(t *testing.T) {
		repo := &fakeCustomerRepo{}
		got, err := NewCustomerService(repo).CreateAPIKey(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(got.APIKey, "llm_") || len(got.APIKey) != 48 {
			t.Errorf("key %q has unexpected format", got.APIKey)
		}
		if repo.gotKeyHash != repository.HashAPIKey(got.APIKey) {
			t.Error("stored hash does not match returned key")
		}
		if got.Prefix != got.APIKey[:12] || repo.gotPrefix != got.Prefix {
			t.Errorf("prefix = %q, stored %q", got.Prefix, repo.gotPrefix)
		}
	})

	t.Run("create when one exists", func(t *testing.T) {
		_, err := NewCustomerService(&fakeCustomerRepo{keyErr: repository.ErrConflict}).CreateAPIKey(ctx, 1)
		if !errors.Is(err, ErrAPIKeyExists) {
			t.Fatalf("err = %v, want ErrAPIKeyExists", err)
		}
	})

	t.Run("rotate when none exists", func(t *testing.T) {
		_, err := NewCustomerService(&fakeCustomerRepo{keyErr: repository.ErrNotFound}).RotateAPIKey(ctx, 1)
		if !errors.Is(err, ErrNoAPIKey) {
			t.Fatalf("err = %v, want ErrNoAPIKey", err)
		}
	})

	t.Run("rotate returns a fresh key", func(t *testing.T) {
		repo := &fakeCustomerRepo{}
		svc := NewCustomerService(repo)
		a, _ := svc.RotateAPIKey(ctx, 1)
		b, _ := svc.RotateAPIKey(ctx, 1)
		if a.APIKey == b.APIKey {
			t.Error("rotation returned the same key twice")
		}
	})
}
