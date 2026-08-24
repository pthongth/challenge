package worker

import (
	"context"
	"log/slog"
	"time"

	"backend-challenge/internal/core/port"
)

const queryTimeout = 5 * time.Second

type UserCountLogger struct {
	repo     port.UserRepository
	logger   *slog.Logger
	interval time.Duration
}

func NewUserCountLogger(repo port.UserRepository, logger *slog.Logger, interval time.Duration) *UserCountLogger {
	return &UserCountLogger{repo: repo, logger: logger, interval: interval}
}

func (w *UserCountLogger) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	w.logger.Info("user count worker started", "interval", w.interval.String())
	for {
		select {
		case <-ctx.Done():
			w.logger.Info("user count worker stopped")
			return
		case <-ticker.C:
			w.logCount(ctx)
		}
	}
}

func (w *UserCountLogger) logCount(ctx context.Context) {
	queryCtx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	count, err := w.repo.Count(queryCtx)
	if err != nil {
		w.logger.Error("failed to count users", "error", err)
		return
	}
	w.logger.Info("total users in database", "count", count)
}
