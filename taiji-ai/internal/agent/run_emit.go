package agent

import (
	"context"

	"github.com/coditary/taiji/internal/events"
)

type eventEmitterKey struct{}
type systemPrefixKey struct{}

// WithEventEmitter lets a tool publish events on the run that called it.
func WithEventEmitter(ctx context.Context, emit func(events.Event)) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, eventEmitterKey{}, emit)
}

// EventEmitterFrom returns the emitter installed by the current run.
func EventEmitterFrom(ctx context.Context) func(events.Event) {
	if ctx == nil {
		return nil
	}
	emit, _ := ctx.Value(eventEmitterKey{}).(func(events.Event))
	return emit
}

func withSystemPrefix(ctx context.Context, system string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, systemPrefixKey{}, system)
}

func systemPrefixFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	system, _ := ctx.Value(systemPrefixKey{}).(string)
	return system
}
