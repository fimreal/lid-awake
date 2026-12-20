//go:build darwin && cgo

package sys

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/ps/IOPowerSources.h>

extern void lidAwakePowerCallback(void *context);

static CFRunLoopSourceRef createPowerSource(uintptr_t handle) {
	return IOPSNotificationCreateRunLoopSource(lidAwakePowerCallback, (void *)handle);
}

static void stopRunLoop(CFRunLoopRef rl) {
	if (rl != NULL) {
		CFRunLoopStop(rl);
	}
}
*/
import "C"

import (
	"context"
	"runtime"
	"runtime/cgo"
	"sync"
	"unsafe"
)

//export lidAwakePowerCallback
func lidAwakePowerCallback(ctx unsafe.Pointer) {
	h := cgo.Handle(uintptr(ctx))
	ch, ok := h.Value().(chan struct{})
	if !ok {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// IOKitPowerWatcher watches macOS IOKit power source / battery change notifications.
type IOKitPowerWatcher struct{}

func NewPowerEventWatcher() *IOKitPowerWatcher {
	return &IOKitPowerWatcher{}
}

func (w *IOKitPowerWatcher) Watch(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{}, 1)
	h := cgo.NewHandle(ch)

	var (
		mu   sync.Mutex
		loop C.CFRunLoopRef
		done = make(chan struct{})
	)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		defer h.Delete()

		src := C.createPowerSource(C.uintptr_t(h))
		if src == 0 {
			return
		}
		defer C.CFRelease(C.CFTypeRef(src))

		rl := C.CFRunLoopGetCurrent()
		C.CFRetain(C.CFTypeRef(rl))
		C.CFRunLoopAddSource(rl, src, C.kCFRunLoopDefaultMode)

		mu.Lock()
		loop = rl
		mu.Unlock()

		for ctx.Err() == nil {
			// Poll with 1s slice so cancellation cannot race with CFRunLoopRun entry.
			C.CFRunLoopRunInMode(C.kCFRunLoopDefaultMode, 1.0, 0)
		}

		mu.Lock()
		loop = 0
		mu.Unlock()

		C.CFRunLoopRemoveSource(rl, src, C.kCFRunLoopDefaultMode)
		C.CFRelease(C.CFTypeRef(rl))
	}()

	go func() {
		<-ctx.Done()
		mu.Lock()
		rl := loop
		mu.Unlock()
		if rl != 0 {
			C.stopRunLoop(rl)
		}
		<-done
		close(ch)
	}()

	return ch
}
