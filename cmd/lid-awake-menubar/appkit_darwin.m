//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
#import <CoreGraphics/CoreGraphics.h>
#include <stdlib.h>
#include <stdint.h>
#include "appkit_darwin.h"

// Exported Go callbacks declared in main_darwin.go.
extern int goMenuBarDidRegisterObservers(void);
extern char *goMenuBarLatestViewModelJSON(void);
extern void goMenuBarOnMenuOpen(void);
extern void goMenuBarOnAction(const char *actionType, const char *arg);
extern void goMenuBarOnSystemWake(void);
extern void goMenuBarOnSessionResignActive(void);
extern void goMenuBarOnSessionBecomeActive(void);

void menubar_inspect_gui_session(
    int *has_ws,
    int *has_uid,
    uint32_t *session_uid,
    int *on_console,
    int *in_ssh
) {
    if (has_ws != NULL) *has_ws = 0;
    if (has_uid != NULL) *has_uid = 0;
    if (session_uid != NULL) *session_uid = 0;
    if (on_console != NULL) *on_console = 0;
    if (in_ssh != NULL) *in_ssh = 0;

    @autoreleasepool {
        const char *sshConn = getenv("SSH_CONNECTION");
        const char *sshTTY = getenv("SSH_TTY");
        if ((sshConn != NULL && sshConn[0] != '\0') || (sshTTY != NULL && sshTTY[0] != '\0')) {
            if (in_ssh != NULL) *in_ssh = 1;
        }

        CFDictionaryRef dict = CGSessionCopyCurrentDictionary();
        if (dict == NULL) {
            return;
        }
        if (has_ws != NULL) *has_ws = 1;

        CFBooleanRef consoleVal = (CFBooleanRef)CFDictionaryGetValue(dict, kCGSessionOnConsoleKey);
        if (consoleVal != NULL && CFGetTypeID(consoleVal) == CFBooleanGetTypeID()) {
            if (on_console != NULL) *on_console = CFBooleanGetValue(consoleVal) ? 1 : 0;
        }

        CFNumberRef uidNum = (CFNumberRef)CFDictionaryGetValue(dict, kCGSessionUserIDKey);
        if (uidNum != NULL && CFGetTypeID(uidNum) == CFNumberGetTypeID()) {
            long long uid64 = -1;
            if (CFNumberGetValue(uidNum, kCFNumberLongLongType, &uid64) && uid64 >= 0 && uid64 <= UINT32_MAX) {
                if (has_uid != NULL) *has_uid = 1;
                if (session_uid != NULL) *session_uid = (uint32_t)uid64;
            }
        }

        CFRelease(dict);
    }
}

static NSString *strVal(NSDictionary *dict, NSString *key) {
    id v = dict[key];
    if ([v isKindOfClass:[NSString class]]) {
        return (NSString *)v;
    }
    return @"";
}

static BOOL boolVal(NSDictionary *dict, NSString *key) {
    id v = dict[key];
    if ([v respondsToSelector:@selector(boolValue)]) {
        return [v boolValue];
    }
    return NO;
}

static uint64_t uint64Val(NSDictionary *dict, NSString *key) {
    id v = dict[key];
    if ([v respondsToSelector:@selector(unsignedLongLongValue)]) {
        return [v unsignedLongLongValue];
    }
    return 0;
}

// Draws crisp 18x18pt monochrome macOS template icons (isTemplate=YES) with distinct silhouettes
// across all 5 visual states so state never relies on color alone (spec §14.2).
static NSImage *createMenuBarIcon(NSString *visualState, NSString *iconStyle) {
    NSSize size = NSMakeSize(18.0, 18.0);
    NSImage *image = [NSImage imageWithSize:size flipped:NO drawingHandler:^BOOL(NSRect dstRect) {
        [[NSColor blackColor] set];

        BOOL solidScreen = [iconStyle isEqualToString:@"solid"];
        BOOL isDegraded = [visualState isEqualToString:@"degraded"];
        BOOL isWarning = [visualState isEqualToString:@"warning"];
        BOOL isThermal = [visualState isEqualToString:@"thermal-locked"];

        // Base laptop screen silhouette: (2.2, 5.8, 13.6, 9.2)
        NSRect screenRect = NSMakeRect(2.2, 5.8, 13.6, 9.2);
        NSBezierPath *screenPath = [NSBezierPath bezierPathWithRoundedRect:screenRect xRadius:1.4 yRadius:1.4];

        if (solidScreen) {
            [screenPath fill];
            // Subtle center dot cutout when cleanly enabled so active state reads as lit.
            if (!isWarning) {
                [[NSGraphicsContext currentContext] saveGraphicsState];
                [[NSGraphicsContext currentContext] setCompositingOperation:NSCompositingOperationClear];
                NSBezierPath *dot = [NSBezierPath bezierPathWithOvalInRect:NSMakeRect(7.6, 9.0, 2.8, 2.8)];
                [dot fill];
                [[NSGraphicsContext currentContext] restoreGraphicsState];
            }
        } else {
            [screenPath setLineWidth:1.4];
            if (isDegraded) {
                CGFloat pattern[2] = {2.4, 1.8};
                [screenPath setLineDash:pattern count:2 phase:0.0];
            }
            [screenPath stroke];
        }

        // Laptop base bar: (0.9, 3.0, 16.2, 1.7)
        NSBezierPath *basePath = [NSBezierPath bezierPathWithRoundedRect:NSMakeRect(0.9, 3.0, 16.2, 1.7)
                                                                 xRadius:0.85
                                                                 yRadius:0.85];
        if (solidScreen) {
            [basePath fill];
        } else {
            [basePath setLineWidth:1.2];
            [basePath stroke];
        }

        // State-specific overlay badges (distinct shapes, monochrome template compatible).
        if (isDegraded) {
            // Diagonal offline slash with clear cutout halo.
            [[NSGraphicsContext currentContext] saveGraphicsState];
            [[NSGraphicsContext currentContext] setCompositingOperation:NSCompositingOperationClear];
            NSBezierPath *halo = [NSBezierPath bezierPath];
            [halo moveToPoint:NSMakePoint(2.2, 2.2)];
            [halo lineToPoint:NSMakePoint(15.8, 15.8)];
            [halo setLineWidth:3.2];
            [halo setLineCapStyle:NSLineCapStyleRound];
            [halo stroke];
            [[NSGraphicsContext currentContext] restoreGraphicsState];

            NSBezierPath *slash = [NSBezierPath bezierPath];
            [slash moveToPoint:NSMakePoint(2.4, 2.4)];
            [slash lineToPoint:NSMakePoint(15.6, 15.6)];
            [slash setLineWidth:1.6];
            [slash setLineCapStyle:NSLineCapStyleRound];
            [slash stroke];
        } else if (isWarning) {
            // Exclamation badge in top-right corner.
            NSRect badgeCut = NSMakeRect(10.6, 9.6, 7.2, 7.2);
            [[NSGraphicsContext currentContext] saveGraphicsState];
            [[NSGraphicsContext currentContext] setCompositingOperation:NSCompositingOperationClear];
            [[NSBezierPath bezierPathWithOvalInRect:badgeCut] fill];
            [[NSGraphicsContext currentContext] restoreGraphicsState];

            NSRect badgeRect = NSMakeRect(11.3, 10.3, 5.8, 5.8);
            [[NSBezierPath bezierPathWithOvalInRect:badgeRect] fill];

            [[NSGraphicsContext currentContext] saveGraphicsState];
            [[NSGraphicsContext currentContext] setCompositingOperation:NSCompositingOperationClear];
            NSBezierPath *stem = [NSBezierPath bezierPathWithRoundedRect:NSMakeRect(13.7, 12.6, 1.0, 2.5)
                                                                 xRadius:0.4
                                                                 yRadius:0.4];
            [stem fill];
            NSBezierPath *bangDot = [NSBezierPath bezierPathWithOvalInRect:NSMakeRect(13.65, 11.1, 1.1, 1.1)];
            [bangDot fill];
            [[NSGraphicsContext currentContext] restoreGraphicsState];
        } else if (isThermal) {
            // Padlock / thermal-stop badge in top-right corner (distinct from warning exclamation).
            NSRect badgeCut = NSMakeRect(10.0, 8.8, 7.8, 8.6);
            [[NSGraphicsContext currentContext] saveGraphicsState];
            [[NSGraphicsContext currentContext] setCompositingOperation:NSCompositingOperationClear];
            [[NSBezierPath bezierPathWithRoundedRect:badgeCut xRadius:1.6 yRadius:1.6] fill];
            [[NSGraphicsContext currentContext] restoreGraphicsState];

            // Shackle arc.
            NSBezierPath *shackle = [NSBezierPath bezierPath];
            [shackle appendBezierPathWithArcWithCenter:NSMakePoint(14.0, 14.2)
                                                radius:1.7
                                            startAngle:0.0
                                              endAngle:180.0];
            [shackle setLineWidth:1.2];
            [shackle stroke];

            // Lock body.
            NSBezierPath *body = [NSBezierPath bezierPathWithRoundedRect:NSMakeRect(11.3, 9.6, 5.4, 4.4)
                                                                 xRadius:0.9
                                                                 yRadius:0.9];
            [body fill];

            // Keyhole dot cutout.
            [[NSGraphicsContext currentContext] saveGraphicsState];
            [[NSGraphicsContext currentContext] setCompositingOperation:NSCompositingOperationClear];
            [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(13.35, 11.15, 1.3, 1.3)] fill];
            [[NSGraphicsContext currentContext] restoreGraphicsState];
        }

        return YES;
    }];
    [image setTemplate:YES];
    return image;
}

@interface LidAwakeMenuController : NSObject <NSMenuDelegate>
@property (nonatomic, strong) NSStatusItem *statusItem;
@property (nonatomic, strong) NSMenu *menu;
@property (nonatomic, copy) NSString *installCommandToCopy;
@property (nonatomic, assign) BOOL hasAppliedVersion;
@property (nonatomic, assign) uint64_t lastAppliedSessionGen;
@property (nonatomic, assign) uint64_t lastAppliedViewVersion;
@end

@implementation LidAwakeMenuController

- (instancetype)init {
    self = [super init];
    if (self) {
        self.statusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
        self.menu = [[NSMenu alloc] initWithTitle:@"Lid Awake"];
        self.menu.autoenablesItems = NO;
        self.menu.delegate = self;
        self.statusItem.menu = self.menu;
        self.installCommandToCopy = @"sudo lid-awake install";
        self.hasAppliedVersion = NO;
        self.lastAppliedSessionGen = 0;
        self.lastAppliedViewVersion = 0;

        NSNotificationCenter *wsnc = [[NSWorkspace sharedWorkspace] notificationCenter];
        [wsnc addObserver:self
                 selector:@selector(handleSystemWake:)
                     name:NSWorkspaceDidWakeNotification
                   object:nil];
        [wsnc addObserver:self
                 selector:@selector(handleSessionResignActive:)
                     name:NSWorkspaceSessionDidResignActiveNotification
                   object:nil];
        [wsnc addObserver:self
                 selector:@selector(handleSessionBecomeActive:)
                     name:NSWorkspaceSessionDidBecomeActiveNotification
                   object:nil];
    }
    return self;
}

- (void)dealloc {
    [[[NSWorkspace sharedWorkspace] notificationCenter] removeObserver:self];
}

- (void)menuWillOpen:(NSMenu *)menu {
    goMenuBarOnMenuOpen();
}

- (void)handleSystemWake:(NSNotification *)note {
    goMenuBarOnSystemWake();
}

- (void)clearPresentedUIImmediately {
    // Immediately wipe menu, tooltip, and VoiceOver text on the main thread when resigning session (spec §14.5).
    [self.menu removeAllItems];
    NSStatusBarButton *button = self.statusItem.button;
    if (button != nil) {
        button.image = createMenuBarIcon(@"degraded", @"degraded");
        button.toolTip = @"";
        [button setAccessibilityLabel:@""];
        [button setAccessibilityHelp:@""];
    }
}

- (void)handleSessionResignActive:(NSNotification *)note {
    [self clearPresentedUIImmediately];
    goMenuBarOnSessionResignActive();
    [self pullAndApplyLatestViewModel];
}

- (void)handleSessionBecomeActive:(NSNotification *)note {
    goMenuBarOnSessionBecomeActive();
    [self pullAndApplyLatestViewModel];
}

- (NSMenuItem *)readOnlyItemWithTitle:(NSString *)title {
    NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title action:nil keyEquivalent:@""];
    item.enabled = NO;
    return item;
}

- (void)pullAndApplyLatestViewModel {
    char *raw = goMenuBarLatestViewModelJSON();
    if (raw == NULL) {
        return;
    }
    NSString *jsonStr = [NSString stringWithUTF8String:raw];
    free(raw);
    if (jsonStr != nil && jsonStr.length > 0) {
        [self applyViewModelJSON:jsonStr];
    }
}

- (void)applyViewModelJSON:(NSString *)jsonStr {
    if (jsonStr == nil || jsonStr.length == 0) {
        return;
    }
    NSData *data = [jsonStr dataUsingEncoding:NSUTF8StringEncoding];
    if (data == nil) {
        return;
    }
    NSError *err = nil;
    id obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:&err];
    if (err != nil || ![obj isKindOfClass:[NSDictionary class]]) {
        return;
    }
    NSDictionary *vm = (NSDictionary *)obj;

    // Monotonic final-render gate: reject any stale (session_gen, view_version) payload.
    uint64_t sessionGen = uint64Val(vm, @"session_gen");
    uint64_t viewVersion = uint64Val(vm, @"view_version");
    if (self.hasAppliedVersion) {
        if (sessionGen < self.lastAppliedSessionGen) {
            return;
        }
        if (sessionGen == self.lastAppliedSessionGen && viewVersion < self.lastAppliedViewVersion) {
            return;
        }
    }
    self.hasAppliedVersion = YES;
    self.lastAppliedSessionGen = sessionGen;
    self.lastAppliedViewVersion = viewVersion;

    BOOL sessionActive = boolVal(vm, @"session_active");
    if (!sessionActive) {
        // Session resigned: keep menu, tooltip, and VoiceOver cleared of any previous user state.
        [self clearPresentedUIImmediately];
        NSString *inactiveHeader = strVal(vm, @"header_title");
        if (inactiveHeader.length > 0) {
            [self.menu addItem:[self readOnlyItemWithTitle:inactiveHeader]];
        }
        return;
    }

    NSString *visualState = strVal(vm, @"visual_state");
    NSString *iconStyle = strVal(vm, @"icon_style");
    NSString *a11y = strVal(vm, @"accessibility_description");
    NSString *tooltip = strVal(vm, @"tooltip");

    NSStatusBarButton *button = self.statusItem.button;
    if (button != nil) {
        button.image = createMenuBarIcon(visualState, iconStyle);
        button.toolTip = tooltip;
        [button setAccessibilityLabel:a11y];
        [button setAccessibilityHelp:a11y];
    }

    self.installCommandToCopy = strVal(vm, @"copy_install_command");
    if (self.installCommandToCopy.length == 0) {
        self.installCommandToCopy = @"sudo lid-awake install";
    }

    [self.menu removeAllItems];

    // Header & status lines (read-only).
    NSString *headerTitle = strVal(vm, @"header_title");
    if (headerTitle.length > 0) {
        [self.menu addItem:[self readOnlyItemWithTitle:headerTitle]];
    }
    NSString *envSummary = strVal(vm, @"env_summary");
    if (envSummary.length > 0) {
        [self.menu addItem:[self readOnlyItemWithTitle:envSummary]];
    }
    NSString *policySummary = strVal(vm, @"policy_summary");
    if (policySummary.length > 0) {
        [self.menu addItem:[self readOnlyItemWithTitle:policySummary]];
    }
    id noticesObj = vm[@"notice_lines"];
    if ([noticesObj isKindOfClass:[NSArray class]]) {
        for (id line in (NSArray *)noticesObj) {
            if ([line isKindOfClass:[NSString class]] && [(NSString *)line length] > 0) {
                [self.menu addItem:[self readOnlyItemWithTitle:(NSString *)line]];
            }
        }
    }

    // Clipboard-only copy install command item when daemon is offline (never executes sudo).
    if (boolVal(vm, @"show_copy_install")) {
        NSMenuItem *copyItem = [[NSMenuItem alloc] initWithTitle:strVal(vm, @"copy_install_title")
                                                          action:@selector(handleCopyInstall:)
                                                   keyEquivalent:@""];
        copyItem.target = self;
        copyItem.enabled = YES;
        [self.menu addItem:copyItem];
    }

    [self.menu addItem:[NSMenuItem separatorItem]];

    // Control actions (disabled when degraded).
    BOOL actionsEnabled = boolVal(vm, @"actions_enabled");

    NSMenuItem *enableAC = [[NSMenuItem alloc] initWithTitle:strVal(vm, @"enable_ac_title")
                                                      action:@selector(handleEnableAC:)
                                               keyEquivalent:@""];
    enableAC.target = self;
    enableAC.enabled = actionsEnabled;
    enableAC.state = boolVal(vm, @"enable_ac_checked") ? NSControlStateValueOn : NSControlStateValueOff;
    [self.menu addItem:enableAC];

    NSMenuItem *enableBatt = [[NSMenuItem alloc] initWithTitle:strVal(vm, @"enable_battery_title")
                                                        action:@selector(handleEnableBattery:)
                                                 keyEquivalent:@""];
    enableBatt.target = self;
    enableBatt.enabled = actionsEnabled;
    enableBatt.state = boolVal(vm, @"enable_battery_checked") ? NSControlStateValueOn : NSControlStateValueOff;
    [self.menu addItem:enableBatt];

    NSMenuItem *timedParent = [[NSMenuItem alloc] initWithTitle:strVal(vm, @"timed_menu_title")
                                                         action:nil
                                                  keyEquivalent:@""];
    timedParent.enabled = actionsEnabled;
    NSMenu *timedMenu = [[NSMenu alloc] initWithTitle:strVal(vm, @"timed_menu_title")];
    timedMenu.autoenablesItems = NO;
    id timedObj = vm[@"timed_options"];
    if ([timedObj isKindOfClass:[NSArray class]]) {
        for (id opt in (NSArray *)timedObj) {
            if (![opt isKindOfClass:[NSDictionary class]]) {
                continue;
            }
            NSString *dur = strVal((NSDictionary *)opt, @"duration");
            NSString *title = strVal((NSDictionary *)opt, @"title");
            NSMenuItem *tItem = [[NSMenuItem alloc] initWithTitle:title
                                                           action:@selector(handleEnableTimed:)
                                                    keyEquivalent:@""];
            tItem.target = self;
            tItem.enabled = actionsEnabled;
            tItem.representedObject = dur;
            [timedMenu addItem:tItem];
        }
    }
    timedParent.submenu = timedMenu;
    [self.menu addItem:timedParent];

    NSMenuItem *disableItem = [[NSMenuItem alloc] initWithTitle:strVal(vm, @"disable_title")
                                                         action:@selector(handleDisable:)
                                                  keyEquivalent:@""];
    disableItem.target = self;
    disableItem.enabled = actionsEnabled;
    [self.menu addItem:disableItem];

    [self.menu addItem:[NSMenuItem separatorItem]];

    // Active leases section: ONLY count, lease_id, and fg/bg tag (zero commands/paths).
    NSString *leaseHeader = strVal(vm, @"lease_section_title");
    [self.menu addItem:[self readOnlyItemWithTitle:leaseHeader]];

    id leasesObj = vm[@"leases"];
    if ([leasesObj isKindOfClass:[NSArray class]]) {
        for (id leaseObj in (NSArray *)leasesObj) {
            if (![leaseObj isKindOfClass:[NSDictionary class]]) {
                continue;
            }
            NSDictionary *ld = (NSDictionary *)leaseObj;
            NSString *leaseID = strVal(ld, @"id");
            NSString *label = strVal(ld, @"label");
            NSString *stopTitle = strVal(ld, @"stop_title");
            BOOL stopEnabled = boolVal(ld, @"stop_enabled");

            NSMenuItem *leaseParent = [[NSMenuItem alloc] initWithTitle:label action:nil keyEquivalent:@""];
            leaseParent.enabled = YES;
            NSMenu *leaseSubmenu = [[NSMenu alloc] initWithTitle:label];
            leaseSubmenu.autoenablesItems = NO;

            NSMenuItem *stopItem = [[NSMenuItem alloc] initWithTitle:stopTitle
                                                              action:@selector(handleStopLease:)
                                                       keyEquivalent:@""];
            stopItem.target = self;
            stopItem.enabled = stopEnabled;
            stopItem.representedObject = leaseID;
            [leaseSubmenu addItem:stopItem];

            leaseParent.submenu = leaseSubmenu;
            [self.menu addItem:leaseParent];
        }
    }

    [self.menu addItem:[NSMenuItem separatorItem]];

    NSMenuItem *refreshItem = [[NSMenuItem alloc] initWithTitle:strVal(vm, @"refresh_title")
                                                         action:@selector(handleRefresh:)
                                                  keyEquivalent:@""];
    refreshItem.target = self;
    refreshItem.enabled = YES;
    [self.menu addItem:refreshItem];

    NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:strVal(vm, @"quit_title")
                                                      action:@selector(handleQuit:)
                                               keyEquivalent:@"q"];
    quitItem.target = self;
    quitItem.enabled = YES;
    [self.menu addItem:quitItem];
}

- (void)handleCopyInstall:(id)sender {
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    [pb clearContents];
    [pb setString:self.installCommandToCopy forType:NSPasteboardTypeString];
}

- (void)handleEnableAC:(id)sender {
    goMenuBarOnAction("enable_ac", "");
}

- (void)handleEnableBattery:(id)sender {
    goMenuBarOnAction("enable_battery", "");
}

- (void)handleEnableTimed:(NSMenuItem *)sender {
    NSString *dur = [sender.representedObject isKindOfClass:[NSString class]] ? sender.representedObject : @"";
    goMenuBarOnAction("enable_timed", dur.UTF8String);
}

- (void)handleDisable:(id)sender {
    goMenuBarOnAction("disable", "");
}

- (void)handleStopLease:(NSMenuItem *)sender {
    NSString *leaseID = [sender.representedObject isKindOfClass:[NSString class]] ? sender.representedObject : @"";
    goMenuBarOnAction("stop_lease", leaseID.UTF8String);
}

- (void)handleRefresh:(id)sender {
    goMenuBarOnAction("refresh", "");
}

- (void)handleQuit:(id)sender {
    // Exits ONLY the menu bar GUI process; never stops LaunchDaemon or active run leases.
    [NSApp terminate:nil];
}

@end

static LidAwakeMenuController *gMenuController = nil;

void menubar_run_app(const char *initial_json) {
    (void)initial_json;
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
        gMenuController = [[LidAwakeMenuController alloc] init];
        // Only start Go polling / first IPC AFTER NSWorkspace session observers are registered
        // and session identity + active status have been re-verified (spec §14.5).
        if (goMenuBarDidRegisterObservers() == 0) {
            gMenuController = nil;
            return;
        }
        [gMenuController pullAndApplyLatestViewModel];
        [app run];
        gMenuController = nil;
    }
}

void menubar_schedule_render(void) {
    CFRunLoopRef mainRL = CFRunLoopGetMain();
    CFRunLoopPerformBlock(mainRL, kCFRunLoopCommonModes, ^{
        if (gMenuController != nil) {
            [gMenuController pullAndApplyLatestViewModel];
        }
    });
    CFRunLoopWakeUp(mainRL);
}

void menubar_terminate_app(void) {
    CFRunLoopRef mainRL = CFRunLoopGetMain();
    CFRunLoopPerformBlock(mainRL, kCFRunLoopCommonModes, ^{
        if (NSApp != nil) {
            [NSApp terminate:nil];
        }
    });
    CFRunLoopWakeUp(mainRL);
}
