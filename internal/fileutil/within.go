package fileutil

import "context"

// Within is what ask answers, or ctx's error once ctx is done. A disk that has
// gone away can hold a system call past any end put to it, so an ask that
// doesn't answer in time is left behind.
func Within[T any](ctx context.Context, ask func() (T, error)) (T, error) {
	type answer struct {
		value T
		err   error
	}
	answered := make(chan answer, 1)
	go func() {
		value, err := ask()
		answered <- answer{value, err}
	}()
	select {
	case a := <-answered:
		return a.value, a.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}
