//go:build darwin && cgo

#ifndef LID_AWAKE_MENUBAR_APPKIT_H
#define LID_AWAKE_MENUBAR_APPKIT_H

#include <stdint.h>

// Inspects the current macOS Quartz GUI session via CGSessionCopyCurrentDictionary().
// Populates:
//   - *has_ws: 1 if WindowServer / Quartz session dictionary is available, 0 otherwise
//   - *has_uid: 1 if kCGSessionUserIDKey was present and valid, 0 otherwise
//   - *session_uid: the graphical session owner's UID when *has_uid == 1
//   - *on_console: 1 if kCGSessionOnConsoleKey is true, 0 otherwise
//   - *in_ssh: 1 if SSH_CONNECTION or SSH_TTY is set, 0 otherwise
void menubar_inspect_gui_session(
    int *has_ws,
    int *has_uid,
    uint32_t *session_uid,
    int *on_console,
    int *in_ssh
);

// Starts the Cocoa NSApplication run loop as an LSUIElement/Accessory menu bar app.
// Registers NSWorkspace session/wake observers FIRST, then calls goMenuBarDidRegisterObservers()
// before starting the event loop so no IPC occurs before observers are active.
void menubar_run_app(const char *initial_json);

// Signals the main run loop (in kCFRunLoopCommonModes) to pull and render the latest ViewModel.
void menubar_schedule_render(void);

// Requests clean termination of the Cocoa app (does not touch daemon or leases).
void menubar_terminate_app(void);

#endif
