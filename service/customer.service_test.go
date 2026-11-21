package service

import (
	"context"
	"errors"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type fakeRegisterRepo struct {
	repository.CustomerRepository
	findErr   error
	createErr error
	gotHash   string
}

func (f *fakeRegisterRepo) FindByEmail(context.Context, string) (*models.Customer, error) {
	if f.findErr != nil {
		return nil, f.findErr
	}
	return &models.Customer{ID: 1}, nil
}

func (f *fakeRegisterRepo) CreateWithWatermark(_ context.Context, c *models.Customer, apiKeyHash string) error {
	f.gotHash = apiKeyHash
	if f.createErr != nil {
		return f.createErr
	}
	c.ID = 7
	return nil
}

func TestRegister(t *testing.T) {
	t.Run("existing email", func(t *testing.T) {
		svc := NewCustomerService(&fakeRegisterRepo{})
		if _, err := svc.Register(context.Background(), &models.Customer{Email: "a@b.c"}); !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("err = %v, want ErrEmailTaken", err)
		}
	})

	t.Run("unique violation race", func(t *testing.T) {
		svc := NewCustomerService(&fakeRegisterRepo{findErr: repository.ErrNotFound, createErr: repository.ErrConflict})
		if _, err := svc.Register(context.Background(), &models.Customer{Email: "a@b.c"}); !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("err = %v, want ErrEmailTaken", err)
		}
	})

	t.Run("lookup failure", func(t *testing.T) {
		svc := NewCustomerService(&fakeRegisterRepo{findErr: errors.New("db down")})
		_, err := svc.Register(context.Background(), &models.Customer{Email: "a@b.c"})
		if err == nil || errors.Is(err, ErrEmailTaken) {
			t.Fatalf("err = %v, want internal error", err)
		}
	})

	t.Run("success stores key digest", func(t *testing.T) {
		repo := &fakeRegisterRepo{findErr: repository.ErrNotFound}
		got, err := NewCustomerService(repo).Register(context.Background(), &models.Customer{Email: "a@b.c"})
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != 7 || !got.IsActive {
			t.Errorf("customer = %+v", got.Customer)
		}
		if repo.gotHash != repository.HashAPIKey(got.APIKey) {
			t.Errorf("stored hash %q does not match returned key", repo.gotHash)
		}
	})
}
