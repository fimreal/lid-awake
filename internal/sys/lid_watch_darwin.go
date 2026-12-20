//go:build darwin && cgo

package sys

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/IOKitLib.h>
#include <IOKit/IOMessage.h>

extern void lidAwakeLidCallback(void *refcon, io_service_t service, natural_t messageType, void *messageArgument);

typedef struct {
	IONotificationPortRef notifyPort;
	io_object_t notification;
	io_service_t service;
	CFRunLoopSourceRef runLoopSource;
} LidWatchState;

static int startLidInterest(uintptr_t handle, LidWatchState *state) {
	state->notifyPort = NULL;
	state->notification = 0;
	state->service = 0;
	state->runLoopSource = NULL;

	CFMutableDictionaryRef matching = IOServiceMatching("IOPMrootDomain");
	if (matching == NULL) {
		return -1;
	}
	io_service_t service = IOServiceGetMatchingService(kIOMainPortDefault, matching);
	if (service == 0) {
		return -2;
	}
	IONotificationPortRef port = IONotificationPortCreate(kIOMainPortDefault);
	if (port == NULL) {
		IOObjectRelease(service);
		return -3;
	}
	io_object_t notification = 0;
	kern_return_t kr = IOServiceAddInterestNotification(
		port,
		service,
		kIOGeneralInterest,
		lidAwakeLidCallback,
		(void *)handle,
		&notification
	);
	if (kr != KERN_SUCCESS) {
		IONotificationPortDestroy(port);
		IOObjectRelease(service);
		return -4;
	}
	state->notifyPort = port;
	state->notification = notification;
	state->service = service;
	state->runLoopSource = IONotificationPortGetRunLoopSource(port);
	return 0;
}

static void stopLidInterest(LidWatchState *state) {
	if (state->notification != 0) {
		IOObjectRelease(state->notification);
		state->notification = 0;
	}
	if (state->notifyPort != NULL) {
		IONotificationPortDestroy(state->notifyPort);
		state->notifyPort = NULL;
	}
	if (state->service != 0) {
		IOObjectRelease(state->service);
		state->service = 0;
	}
	state->runLoopSource = NULL;
}

static void stopLidRunLoop(CFRunLoopRef rl) {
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

//export lidAwakeLidCallback
func lidAwakeLidCallback(refcon unsafe.Pointer, service C.io_service_t, messageType C.natural_t, messageArgument unsafe.Pointer) {
	_, _, _ = service, messageType, messageArgument
	h := cgo.Handle(uintptr(refcon))
	ch, ok := h.Value().(chan struct{})
	if !ok {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// IOKitLidWatcher watches macOS IOKit IOPMrootDomain interest notifications for lid state changes (spec section 4.5.1).
type IOKitLidWatcher struct{}

func NewLidEventWatcher() *IOKitLidWatcher {
	return &IOKitLidWatcher{}
}

func (w *IOKitLidWatcher) Watch(ctx context.Context) <-chan struct{} {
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

		var state C.LidWatchState
		if C.startLidInterest(C.uintptr_t(h), &state) != 0 {
			return
		}
		defer C.stopLidInterest(&state)

		rl := C.CFRunLoopGetCurrent()
		C.CFRetain(C.CFTypeRef(rl))
		C.CFRunLoopAddSource(rl, state.runLoopSource, C.kCFRunLoopDefaultMode)

		mu.Lock()
		loop = rl
		mu.Unlock()

		for ctx.Err() == nil {
			C.CFRunLoopRunInMode(C.kCFRunLoopDefaultMode, 1.0, 0)
		}

		mu.Lock()
		loop = 0
		mu.Unlock()

		C.CFRunLoopRemoveSource(rl, state.runLoopSource, C.kCFRunLoopDefaultMode)
		C.CFRelease(C.CFTypeRef(rl))
	}()

	go func() {
		<-ctx.Done()
		mu.Lock()
		rl := loop
		mu.Unlock()
		if rl != 0 {
			C.stopLidRunLoop(rl)
		}
		<-done
		close(ch)
	}()

	return ch
}
