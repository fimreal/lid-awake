//go:build darwin && cgo

#ifndef LID_AWAKE_MENUBAR_APPKIT_H
#define LID_AWAKE_MENUBAR_APPKIT_H

// Returns 1 if a macOS graphical desktop session (WindowServer) is reachable, 0 otherwise.
// When returning 1, sets *session_active_out to 1 if this session is currently on console, else 0.
int menubar_check_gui_session(int *session_active_out);

// Starts the Cocoa NSApplication run loop as an LSUIElement/Accessory menu bar app.
// Blocks until the user quits or menubar_terminate_app() is called.
void menubar_run_app(const char *initial_json);

// Schedules an async main-thread update of the NSStatusItem and NSMenu from a ViewModel JSON string.
void menubar_apply_viewmodel_json(const char *json_str);

// Requests clean termination of the Cocoa app (does not touch daemon or leases).
void menubar_terminate_app(void);

#endif
