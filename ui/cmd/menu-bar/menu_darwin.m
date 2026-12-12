#import <Cocoa/Cocoa.h>
#include "menu.h"
#import "cover_flow.h"

extern void panoraMenuAction(int action);
extern uint64_t panoraMenuVisibility(int open);
extern void panoraMenuImageAction(int action, uint64_t view, const char *instance, const char *history, int64_t imageID);
static NSStatusItem *statusItem;
static NSPopover *popover;
static NSMenu *trackingMenu;
static PanoraCoverFlow *coverFlow;
static NSTextField *wallpaperTitle, *wallpaperResolution, *wallpaperSource, *shortcuts, *notice;
static NSButton *rotationButton, *openButton;
static BOOL canSave, canExclude, canStop;
static NSString *shownInstance, *shownHistory;
static int64_t shownImage;
static NSString *announcedFeedback;
static uint64_t viewGeneration;
static id localEventMonitor, globalMouseMonitor;

int panoraIsMenuBundle(void) {
    return [[NSBundle mainBundle].bundleIdentifier isEqualToString:@"org.panora.menu"];
}

static void openPanora(BOOL about) {
    NSURL *bundle = [NSBundle mainBundle].bundleURL;
    NSURL *client = bundle.URLByDeletingLastPathComponent.URLByDeletingLastPathComponent.URLByDeletingLastPathComponent;
    if (![[NSBundle bundleWithURL:client].bundleIdentifier isEqualToString:@"org.panora.app"]) return;
    NSWorkspaceOpenConfiguration *configuration = [NSWorkspaceOpenConfiguration configuration];
    configuration.activates = YES;
    if (about) {
        // Wails forwards About from the new process to an existing window.
        configuration.createsNewApplicationInstance = YES;
        configuration.arguments = @[@"--about"];
    }
    [[NSWorkspace sharedWorkspace] openApplicationAtURL:client configuration:configuration completionHandler:nil];
}

@interface PanoraMenuTarget : NSObject <NSPopoverDelegate>
- (void)activate:(id)sender;
- (void)togglePopover:(NSStatusBarButton *)sender;
@end

static PanoraMenuTarget *target;

static void showDetails(NSString *title, NSString *source, NSString *resolution) {
    wallpaperTitle.stringValue = title ?: @"";
    wallpaperResolution.stringValue = resolution ?: @"";
    wallpaperSource.stringValue = source ?: @"";
    wallpaperTitle.hidden = !title.length;
    wallpaperResolution.hidden = !resolution.length;
    wallpaperSource.hidden = !source.length;
}

static void showImageActions(BOOL save, BOOL exclude, NSString *instance, NSString *history, int64_t imageID) {
    [shownInstance release];
    [shownHistory release];
    shownInstance = [instance retain];
    shownHistory = [history retain];
    shownImage = imageID;
    canSave = save;
    canExclude = exclude;
}

static void showNotice(NSString *status, NSString *feedback) {
    NSString *message = status ?: @"";
    NSString *prefix = @"Panora — ";
    if ([message hasPrefix:prefix]) message = [message substringFromIndex:prefix.length];
    if ([message isEqualToString:@"rotation paused"] || [message isEqualToString:@"rotation running"]) message = @"";
    notice.stringValue = feedback.length ? feedback : message;
    if (![announcedFeedback isEqualToString:feedback]) {
        [announcedFeedback release];
        announcedFeedback = [feedback copy];
        if (feedback.length) {
            NSAccessibilityPostNotificationWithUserInfo(NSApp, NSAccessibilityAnnouncementRequestedNotification,
                @{NSAccessibilityAnnouncementKey: feedback, NSAccessibilityPriorityKey: @(NSAccessibilityPriorityMedium)});
        }
    }
}

@implementation PanoraMenuTarget
- (void)addItem:(NSString *)title tag:(NSInteger)tag enabled:(BOOL)enabled represented:(id)represented toMenu:(NSMenu *)menu {
    NSMenuItem *item = [menu addItemWithTitle:title action:@selector(activate:) keyEquivalent:@""];
    item.target = self;
    item.tag = tag;
    item.enabled = enabled;
    item.representedObject = represented;
}

- (void)showActionsAtButton:(NSButton *)button wallpaper:(BOOL)wallpaper {
    if (trackingMenu) return;
    NSMenu *menu = [[NSMenu alloc] initWithTitle:wallpaper ? @"Wallpaper actions" : @"Panora"];
    menu.autoenablesItems = NO;
    if (wallpaper) {
        // Bind the menu to the image on screen when it opened. The service
        // rechecks this identity even if the wallpaper changes during menu tracking.
        NSDictionary *identity = @{
            @"view": @(viewGeneration), @"instance": shownInstance ?: @"",
            @"history": shownHistory ?: @"", @"image": @(shownImage),
        };
        [self addItem:@"Save" tag:PanoraSave enabled:canSave represented:identity toMenu:menu];
        [self addItem:@"Exclude" tag:PanoraExclude enabled:canExclude represented:identity toMenu:menu];
        [menu addItem:NSMenuItem.separatorItem];
    } else {
        [self addItem:@"Open Panora" tag:PanoraOpen enabled:YES represented:nil toMenu:menu];
    }
    [self addItem:@"About Panora" tag:PanoraAbout enabled:YES represented:nil toMenu:menu];
    [self addItem:@"Stop Service & Quit…" tag:PanoraStop enabled:canStop represented:nil toMenu:menu];
    trackingMenu = menu;
    [menu popUpMenuPositioningItem:nil atLocation:NSMakePoint(NSMinX(button.bounds), NSMinY(button.bounds)) inView:button];
    trackingMenu = nil;
    [menu release];
}

- (void)activate:(id)sender {
    NSInteger tag = [sender tag];
    if (tag == PanoraMore) {
        [self showActionsAtButton:sender wallpaper:YES];
        return;
    }
    if (tag == PanoraClose) {
        [popover performClose:sender];
        return;
    }
    if (tag == PanoraSave || tag == PanoraExclude) {
        NSDictionary *identity = [sender representedObject];
        uint64_t view = [identity[@"view"] unsignedLongLongValue];
        int64_t imageID = [identity[@"image"] longLongValue];
        NSString *instance = identity[@"instance"], *history = identity[@"history"];
        if (view != viewGeneration || imageID != shownImage ||
            ![instance isEqualToString:shownInstance] || ![history isEqualToString:shownHistory]) {
            showNotice(nil, @"Wallpaper changed. Review the preview before trying again.");
            return;
        }
        if (imageID <= 0 || !(tag == PanoraSave ? canSave : canExclude)) return;
        canSave = canExclude = NO;
        panoraMenuImageAction((int)tag, view, instance.UTF8String, history.UTF8String, imageID);
        return;
    }
    if (tag == PanoraOpen || tag == PanoraAbout) {
        [popover performClose:nil];
        openPanora(tag == PanoraAbout);
        return;
    }
    if (tag == PanoraStop) {
        [popover performClose:nil];
        NSAlert *alert = [[NSAlert alloc] init];
        alert.messageText = @"Stop the Panora service and close the menu?";
        alert.informativeText = @"The last wallpaper stays in place. Your start-at-login preference is kept.";
        [alert addButtonWithTitle:@"Stop Service & Quit"];
        [alert addButtonWithTitle:@"Cancel"];
        NSModalResponse result = [alert runModal];
        [alert release];
        if (result != NSAlertFirstButtonReturn) return;
        canStop = NO;
    }
    if (tag == PanoraPrevious || tag == PanoraNext) {
        NSEventType eventType = NSApp.currentEvent.type;
        if (eventType == NSEventTypeLeftMouseDown || eventType == NSEventTypeLeftMouseUp) {
            // Release the transient popup before applying the wallpaper so a
            // trackpad gesture immediately after the click can go to macOS.
            BOOL animates = popover.animates;
            popover.animates = NO;
            [popover close];
            popover.animates = animates;
        }
    }
    panoraMenuAction((int)tag);
}

- (void)togglePopover:(NSStatusBarButton *)sender {
    if (NSApp.currentEvent.type == NSEventTypeRightMouseUp) {
        [popover performClose:sender];
        [self showActionsAtButton:sender wallpaper:NO];
        return;
    }
    if (popover.shown) {
        [popover performClose:sender];
    } else {
        [popover showRelativeToRect:sender.bounds ofView:sender preferredEdge:NSRectEdgeMinY];
    }
}

- (void)popoverWillShow:(NSNotification *)notification {
    viewGeneration = panoraMenuVisibility(1);
    [coverFlow reset];
    showDetails(nil, nil, nil);
    showImageActions(NO, NO, nil, nil, 0);
    showNotice(nil, nil);
    NSEventMask mouseDown = NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown | NSEventMaskOtherMouseDown;
    // An accessory app can show the popover while another app remains active.
    // Observe that app's clicks without consuming them.
    globalMouseMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:mouseDown handler:^(NSEvent *event) {
        if (!trackingMenu) [popover performClose:nil];
    }];
    localEventMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown | mouseDown handler:^NSEvent *(NSEvent *event) {
        if (event.type != NSEventTypeKeyDown) {
            // The status button handles its own click on mouse-up.
            if (!trackingMenu && event.window != openButton.window && event.window != statusItem.button.window) {
                [popover performClose:nil];
            }
            return event;
        }
        if (event.window != openButton.window) return event;
        NSString *key = event.charactersIgnoringModifiers;
        if ([key isEqualToString:@"\033"]) {
            [popover performClose:nil];
            return nil;
        }
        NSEventModifierFlags modifiers = NSEventModifierFlagCommand | NSEventModifierFlagControl |
            NSEventModifierFlagOption | NSEventModifierFlagShift;
        if (key.length == 1 && !(event.modifierFlags & modifiers)) {
            unichar arrow = [key characterAtIndex:0];
            if (arrow == NSLeftArrowFunctionKey || arrow == NSRightArrowFunctionKey) {
                NSButton *button = arrow == NSLeftArrowFunctionKey ? coverFlow.previousButton : coverFlow.nextButton;
                if (button.enabled && !event.isARepeat) [self activate:button];
                return nil;
            }
        }
        return event;
    }];
}

- (void)popoverDidShow:(NSNotification *)notification {
    NSButton *focus = coverFlow.nextButton;
    [openButton.window makeFirstResponder:focus.enabled && !focus.hidden ? focus : openButton];
}

- (void)popoverWillClose:(NSNotification *)notification {
    if (globalMouseMonitor) [NSEvent removeMonitor:globalMouseMonitor];
    if (localEventMonitor) [NSEvent removeMonitor:localEventMonitor];
    globalMouseMonitor = localEventMonitor = nil;
    viewGeneration = panoraMenuVisibility(0);
    [coverFlow reset];
    showDetails(nil, nil, nil);
    showImageActions(NO, NO, nil, nil, 0);
    showNotice(nil, nil);
}
@end

static NSButton *actionButton(NSString *title, NSInteger tag) {
    NSButton *button = [NSButton buttonWithTitle:title target:target action:@selector(activate:)];
    button.tag = tag;
    button.accessibilityLabel = title;
    return button;
}

static NSTextField *centeredLabel(NSString *text, NSFont *font, NSColor *color) {
    NSTextField *label = [NSTextField labelWithString:text];
    label.font = font;
    label.textColor = color;
    label.alignment = NSTextAlignmentCenter;
    label.lineBreakMode = NSLineBreakByTruncatingTail;
    [label setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow
                                     forOrientation:NSLayoutConstraintOrientationHorizontal];
    return label;
}

// Monochrome adaptation of the approved Canyon Passage app SVG: the sun and
// foreground cliff paths retain its 1024-unit geometry. AppKit supplies tint.
static NSImage *panoraTrayImage(void) {
    NSImage *image = [NSImage imageWithSize:NSMakeSize(18, 18) flipped:YES drawingHandler:^BOOL(NSRect rect) {
        NSAffineTransform *transform = [NSAffineTransform transform];
        [transform scaleXBy:rect.size.width / 1024.0 yBy:rect.size.height / 1024.0];
        [transform concat];
        [[NSColor blackColor] setFill];
        [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(536, 221, 232, 232)] fill];
        NSPoint left[] = {
            {96, 465}, {211, 465}, {211, 529}, {282, 529}, {282, 605},
            {349, 605}, {349, 687}, {431, 758}, {403, 928}, {96, 928},
        };
        NSPoint right[] = {
            {928, 507}, {829, 507}, {829, 580}, {764, 580}, {764, 655},
            {705, 655}, {627, 765}, {655, 928}, {928, 928},
        };
        NSBezierPath *cliffs = [NSBezierPath bezierPath];
        [cliffs moveToPoint:left[0]];
        [cliffs appendBezierPathWithPoints:left + 1 count:sizeof(left) / sizeof(left[0]) - 1];
        [cliffs closePath];
        [cliffs moveToPoint:right[0]];
        [cliffs appendBezierPathWithPoints:right + 1 count:sizeof(right) / sizeof(right[0]) - 1];
        [cliffs closePath];
        [cliffs fill];
        return YES;
    }];
    image.template = YES;
    return image;
}

static void installMenu(void) {
    target = [[PanoraMenuTarget alloc] init];
    statusItem = [[[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength] retain];
    statusItem.button.image = panoraTrayImage();
    statusItem.button.accessibilityLabel = @"Panora";
    statusItem.button.toolTip = @"Panora wallpaper controls";
    statusItem.button.target = target;
    statusItem.button.action = @selector(togglePopover:);
    [statusItem.button sendActionOn:NSEventMaskLeftMouseUp | NSEventMaskRightMouseUp];

    popover = [[NSPopover alloc] init];
    popover.behavior = NSPopoverBehaviorTransient;
    popover.delegate = target;
    NSSize contentSize = NSMakeSize(420, 360);
    NSViewController *controller = [[NSViewController alloc] init];
    NSView *content = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, contentSize.width, contentSize.height)];
    controller.view = content;
    popover.contentViewController = controller;
    [controller release];
    [content release];

    NSTextField *heading = [NSTextField labelWithString:@"Panora"];
    heading.font = [NSFont systemFontOfSize:15 weight:NSFontWeightSemibold];
    NSButton *close = actionButton(@"", PanoraClose);
    close.image = [NSImage imageWithSystemSymbolName:@"xmark" accessibilityDescription:nil];
    close.bordered = NO;
    close.toolTip = close.accessibilityLabel = @"Close popover";
    NSView *header = [[[NSView alloc] initWithFrame:NSZeroRect] autorelease];
    heading.translatesAutoresizingMaskIntoConstraints = NO;
    close.translatesAutoresizingMaskIntoConstraints = NO;
    [header addSubview:heading];
    [header addSubview:close];
    [NSLayoutConstraint activateConstraints:@[
        [header.heightAnchor constraintEqualToConstant:24],
        [heading.leadingAnchor constraintEqualToAnchor:header.leadingAnchor],
        [heading.centerYAnchor constraintEqualToAnchor:header.centerYAnchor],
        [close.trailingAnchor constraintEqualToAnchor:header.trailingAnchor],
        [close.centerYAnchor constraintEqualToAnchor:header.centerYAnchor],
        [close.widthAnchor constraintEqualToConstant:28],
    ]];

    coverFlow = [[PanoraCoverFlow alloc] initWithTarget:target action:@selector(activate:)];
    [coverFlow.widthAnchor constraintEqualToConstant:contentSize.width - 24].active = YES;
    [coverFlow.heightAnchor constraintEqualToConstant:164].active = YES;

    NSFont *caption = [NSFont systemFontOfSize:12];
    shortcuts = centeredLabel(@"← Previous      Next →", caption, NSColor.secondaryLabelColor);
    wallpaperTitle = centeredLabel(@"", [NSFont systemFontOfSize:15 weight:NSFontWeightSemibold], NSColor.labelColor);
    wallpaperResolution = centeredLabel(@"", caption, NSColor.secondaryLabelColor);
    wallpaperSource = centeredLabel(@"", caption, NSColor.secondaryLabelColor);
    NSStackView *details = [NSStackView stackViewWithViews:@[wallpaperTitle, wallpaperResolution, wallpaperSource]];
    details.orientation = NSUserInterfaceLayoutOrientationVertical;
    details.alignment = NSLayoutAttributeLeading;
    details.spacing = 3;
    for (NSTextField *field in details.arrangedSubviews) {
        [field.widthAnchor constraintEqualToAnchor:details.widthAnchor].active = YES;
    }

    rotationButton = actionButton(@"Pause rotation", PanoraPause);
    rotationButton.imagePosition = NSImageLeading;
    openButton = actionButton(@"Open Panora", PanoraOpen);
    NSStackView *controls = [NSStackView stackViewWithViews:@[rotationButton, openButton]];
    controls.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    controls.spacing = 10;
    notice = [NSTextField wrappingLabelWithString:@""];
    notice.font = caption;
    notice.textColor = NSColor.secondaryLabelColor;
    notice.alignment = NSTextAlignmentCenter;
    notice.maximumNumberOfLines = 2;

    NSStackView *layout = [NSStackView stackViewWithViews:@[header, coverFlow, shortcuts, details, controls, notice]];
    [coverFlow release];
    layout.translatesAutoresizingMaskIntoConstraints = NO;
    layout.orientation = NSUserInterfaceLayoutOrientationVertical;
    layout.alignment = NSLayoutAttributeCenterX;
    layout.spacing = 7;
    [content addSubview:layout];
    [NSLayoutConstraint activateConstraints:@[
        [layout.topAnchor constraintEqualToAnchor:content.topAnchor constant:12],
        [layout.bottomAnchor constraintLessThanOrEqualToAnchor:content.bottomAnchor constant:-12],
        [layout.leadingAnchor constraintEqualToAnchor:content.leadingAnchor constant:12],
        [layout.trailingAnchor constraintEqualToAnchor:content.trailingAnchor constant:-12],
        [header.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [coverFlow.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [shortcuts.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [details.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [notice.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [notice.heightAnchor constraintEqualToConstant:30],
    ]];
    popover.contentSize = contentSize;
}

void panoraUpdateMenu(char *text, int previous, int pause, int paused, int next, int stop,
                      uint64_t view, char *title, char *source, char *resolution, char *hint,
                      char *acceptedHistory, int64_t cursor, int loading, int busy, void *data, size_t length,
                      void *previousData, size_t previousLength, void *nextData, size_t nextLength,
                      int save, int exclude, char *instance, char *history, int64_t imageID, char *feedback) {
    NSString *message = [[NSString alloc] initWithUTF8String:text];
    NSString *titleLabel = [[NSString alloc] initWithUTF8String:title];
    NSString *sourceLabel = [[NSString alloc] initWithUTF8String:source];
    NSString *resolutionLabel = [[NSString alloc] initWithUTF8String:resolution];
    NSString *previewHint = [[NSString alloc] initWithUTF8String:hint];
    NSString *acceptedEntry = [[NSString alloc] initWithUTF8String:acceptedHistory];
    NSString *instanceID = [[NSString alloc] initWithUTF8String:instance];
    NSString *historyID = [[NSString alloc] initWithUTF8String:history];
    NSString *feedbackLabel = [[NSString alloc] initWithUTF8String:feedback];
    NSData *thumbnail = length ? [[NSData alloc] initWithBytes:data length:length] : nil;
    NSData *previousThumbnail = previousLength ? [[NSData alloc] initWithBytes:previousData length:previousLength] : nil;
    NSData *nextThumbnail = nextLength ? [[NSData alloc] initWithBytes:nextData length:nextLength] : nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!statusItem) installMenu();
        rotationButton.enabled = pause;
        rotationButton.title = paused ? @"Resume rotation" : @"Pause rotation";
        rotationButton.image = [NSImage imageWithSystemSymbolName:paused ? @"play.fill" : @"pause.fill" accessibilityDescription:nil];
        rotationButton.accessibilityLabel = rotationButton.title;
        rotationButton.tag = paused ? PanoraResume : PanoraPause;
        canStop = stop;
        if (popover.shown && view == viewGeneration) {
            [coverFlow setPreviousAvailable:previous nextAvailable:next];
            // Keep the image and its labels together while the accepted
            // successor is loading. Its mutations become available with it.
            BOOL holding = (loading || busy) && coverFlow.hasPaintedWallpaper;
            if (!holding) {
                [coverFlow showCurrent:thumbnail previous:previousThumbnail next:nextThumbnail
                              history:acceptedEntry cursor:cursor loading:loading hint:previewHint];
                showDetails(titleLabel, sourceLabel, resolutionLabel);
            }
            shortcuts.hidden = !acceptedEntry.length && !next;
            showImageActions(!holding && save, !holding && exclude, instanceID, historyID, imageID);
            showNotice(message, feedbackLabel);
        }
        [message release];
        [titleLabel release];
        [sourceLabel release];
        [acceptedEntry release];
        [resolutionLabel release];
        [previewHint release];
        [thumbnail release];
        [previousThumbnail release];
        [nextThumbnail release];
        [feedbackLabel release];
        [historyID release];
        [instanceID release];
    });
}

void panoraRunMenu(void) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
        [app run];
        [popover close];
        [popover release];
        popover = nil;
        if (statusItem) [[NSStatusBar systemStatusBar] removeStatusItem:statusItem];
        [statusItem release];
        statusItem = nil;
        [target release];
        target = nil;
    }
}

void panoraQuitMenu(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [trackingMenu cancelTracking];
        [NSApp stop:nil];
        // Wake the AppKit event loop if it is waiting for an event.
        NSEvent *wake = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
            location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0
            context:nil subtype:0 data1:0 data2:0];
        [NSApp postEvent:wake atStart:YES];
    });
}
