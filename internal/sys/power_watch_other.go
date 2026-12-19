//go:build !darwin || !cgo

package sys

import "context"

// NoopPowerWatcher is used on non-darwin or non-cgo builds.
type NoopPowerWatcher struct{}

func NewPowerEventWatcher() *NoopPowerWatcher {
	return &NoopPowerWatcher{}
}

func (NoopPowerWatcher) Watch(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}
