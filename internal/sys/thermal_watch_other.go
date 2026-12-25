//go:build !darwin

package sys

import "context"

// NoopThermalWatcher is used on non-macOS platforms; periodic reconciliation still runs.
type NoopThermalWatcher struct{}

func NewThermalEventWatcher() *NoopThermalWatcher {
	return &NoopThermalWatcher{}
}

func (NoopThermalWatcher) Watch(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}
