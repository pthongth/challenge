package worker

import (
	"bytes"
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"backend-challenge/internal/core/domain"
)

type countingRepo struct {
	calls atomic.Int64
}

func (r *countingRepo) Count(context.Context) (int64, error) {
	return r.calls.Add(1), nil
}

func (r *countingRepo) Create(context.Context, *domain.User) (*domain.User, error) {
	panic("not used")
}
func (r *countingRepo) GetByID(context.Context, string) (*domain.User, error)    { panic("not used") }
func (r *countingRepo) GetByEmail(context.Context, string) (*domain.User, error) { panic("not used") }
func (r *countingRepo) List(context.Context) ([]domain.User, error)              { panic("not used") }
func (r *countingRepo) Update(context.Context, string, domain.UserUpdate) (*domain.User, error) {
	panic("not used")
}
func (r *countingRepo) Delete(context.Context, string) error { panic("not used") }

func TestUserCountLoggerTicksAndStops(t *testing.T) {
	repo := &countingRepo{}
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		NewUserCountLogger(repo, logger, 10*time.Millisecond).Run(ctx)
		close(done)
	}()

	deadline := time.After(2 * time.Second)
	for repo.calls.Load() < 2 {
		select {
		case <-deadline:
			t.Fatalf("worker ticked %d times, want >= 2", repo.calls.Load())
		case <-time.After(5 * time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not stop after context cancellation")
	}

	if !bytes.Contains(buf.Bytes(), []byte("total users in database")) {
		t.Errorf("log output missing count message:\n%s", buf.String())
	}
}
