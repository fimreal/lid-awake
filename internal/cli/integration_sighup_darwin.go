//go:build darwin && integration

package cli

/*
#include <signal.h>
static void reset_sighup_default(void) {
	signal(SIGHUP, SIG_DFL);
}
*/
import "C"

func resetSIGHUPDefaultForTest() {
	C.reset_sighup_default()
}
