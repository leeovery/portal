package resolver

import (
	"context"
	"time"
)

func GitRunnerWithin(ctx context.Context, bound time.Duration) GitRunner {
	return GitRunner{ctx: ctx, bound: bound}
}
