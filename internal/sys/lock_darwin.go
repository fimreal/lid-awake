//go:build darwin && cgo

package sys

/*
#include <dlfcn.h>
#include <stdlib.h>

static const char *loginFrameworkPath = "/System/Library/PrivateFrameworks/login.framework/Versions/Current/login";

typedef void (*sac_lock_fn)(void);

static int probeSACLockScreen(char **errOut) {
	void *handle = dlopen(loginFrameworkPath, RTLD_LAZY);
	if (handle == NULL) {
		const char *e = dlerror();
		if (errOut != NULL) {
			*errOut = (char *)(e != NULL ? e : "dlopen failed");
		}
		return -1;
	}
	dlerror();
	void *sym = dlsym(handle, "SACLockScreenImmediate");
	if (sym == NULL) {
		const char *e = dlerror();
		if (errOut != NULL) {
			*errOut = (char *)(e != NULL ? e : "dlsym SACLockScreenImmediate returned NULL");
		}
		dlclose(handle);
		return -2;
	}
	dlclose(handle);
	return 0;
}

static int callSACLockScreen(char **errOut) {
	void *handle = dlopen(loginFrameworkPath, RTLD_LAZY);
	if (handle == NULL) {
		const char *e = dlerror();
		if (errOut != NULL) {
			*errOut = (char *)(e != NULL ? e : "dlopen failed");
		}
		return -1;
	}
	dlerror();
	void *sym = dlsym(handle, "SACLockScreenImmediate");
	if (sym == NULL) {
		const char *e = dlerror();
		if (errOut != NULL) {
			*errOut = (char *)(e != NULL ? e : "dlsym SACLockScreenImmediate returned NULL");
		}
		dlclose(handle);
		return -2;
	}
	sac_lock_fn fn = (sac_lock_fn)sym;
	fn();
	dlclose(handle);
	return 0;
}
*/
import "C"

import "fmt"

// ProbeSACLockScreenSymbol verifies that login.framework can be opened via dlopen
// and that SACLockScreenImmediate resolves to a non-nil symbol without triggering lock.
func ProbeSACLockScreenSymbol() error {
	var cErr *C.char
	rc := C.probeSACLockScreen(&cErr)
	if rc != 0 {
		msg := "unknown error"
		if cErr != nil {
			msg = C.GoString(cErr)
		}
		return fmt.Errorf("probe SACLockScreenImmediate (code %d): %s", int(rc), msg)
	}
	return nil
}

// LockScreenImmediate locks the current macOS GUI login session via SACLockScreenImmediate
// loaded dynamically from login.framework (no Accessibility permission required, spec section 1.2 & 4.5.4).
func LockScreenImmediate() error {
	var cErr *C.char
	rc := C.callSACLockScreen(&cErr)
	if rc != 0 {
		msg := "unknown error"
		if cErr != nil {
			msg = C.GoString(cErr)
		}
		return fmt.Errorf("SACLockScreenImmediate failed (code %d): %s", int(rc), msg)
	}
	return nil
}
