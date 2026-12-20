//go:build !darwin || !cgo

package sys

import "context"

// NoopLidWatcher is used on non-darwin or non-cgo builds.
type NoopLidWatcher struct{}

func NewLidEventWatcher() *NoopLidWatcher {
	return &NoopLidWatcher{}
}

func (NoopLidWatcher) Watch(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}
