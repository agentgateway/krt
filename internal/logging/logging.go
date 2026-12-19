// Package logging provides package-level loggers that follow slog.SetDefault.
package logging

import (
	"context"
	"log/slog"
	"slices"
)

// New returns a logger tagged with component that resolves slog.Default() on
// every call.
//
// A package-level `var log = slog.With(...)` binds whatever handler is the
// default during package init. Applications call slog.SetDefault later, so such
// a logger never reaches their handler: debug records are dropped, and the rest
// are flattened into an INFO message through the log package.
func New(component string) *slog.Logger {
	return slog.New(handler{}).With("component", component)
}

// handler forwards to slog.Default().Handler(), replaying any WithAttrs and
// WithGroup calls on top of it.
type handler struct {
	ops []func(slog.Handler) slog.Handler
}

func (h handler) resolve() slog.Handler {
	out := slog.Default().Handler()
	for _, op := range h.ops {
		out = op(out)
	}
	return out
}

func (h handler) Enabled(ctx context.Context, level slog.Level) bool {
	return slog.Default().Handler().Enabled(ctx, level)
}

func (h handler) Handle(ctx context.Context, r slog.Record) error {
	return h.resolve().Handle(ctx, r)
}

func (h handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.with(func(x slog.Handler) slog.Handler { return x.WithAttrs(attrs) })
}

func (h handler) WithGroup(name string) slog.Handler {
	return h.with(func(x slog.Handler) slog.Handler { return x.WithGroup(name) })
}

func (h handler) with(op func(slog.Handler) slog.Handler) slog.Handler {
	return handler{ops: append(slices.Clip(h.ops), op)}
}
