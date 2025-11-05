package log

import (
	"context"
	"log/slog"
)

type contextKey struct{}

func WithLogger(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, contextKey{}, logger)
}

func LoggerFromContext(ctx context.Context) *slog.Logger {
	log, ok := ctx.Value(contextKey{}).(*slog.Logger)
	if ok {
		return log
	}
	return slog.Default()
}
