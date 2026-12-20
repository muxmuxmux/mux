package localmx

import "context"

type olderHistoryKey struct{}

// WithOlderHistory marks an explicit backward page as quiet even at a timestamp tie.
func WithOlderHistory(ctx context.Context) context.Context {
	return context.WithValue(ctx, olderHistoryKey{}, true)
}

// WithOlderHistoryGuard lets a view-scoped backfill stop before saving data after its scope changes.
func WithOlderHistoryGuard(ctx context.Context, allowed func() bool) context.Context {
	return context.WithValue(ctx, olderHistoryGuardKey{}, allowed)
}

type olderHistoryGuardKey struct{}

// OlderHistoryAllowed revalidates a view-scoped history page at provider entry.
func OlderHistoryAllowed(ctx context.Context) bool { return olderHistoryAllowed(ctx) }

func olderHistoryAllowed(ctx context.Context) bool {
	allowed, _ := ctx.Value(olderHistoryGuardKey{}).(func() bool)
	return allowed == nil || allowed()
}
