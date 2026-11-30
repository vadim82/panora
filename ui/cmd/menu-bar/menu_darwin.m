#import <Cocoa/Cocoa.h>
#include "menu.h"

extern void panoraMenuAction(int action);
extern uint64_t panoraMenuVisibility(int open);
extern void panoraMenuImageAction(int action, uint64_t view, const char *instance, const char *history, int64_t imageID);
static NSStatusItem *statusItem;
static NSPopover *popover;
static NSTextField *statusLabel, *metadata, *placeholder, *imageFeedback;
static NSImageView *previewImage;
static NSButton *previousButton, *rotationButton, *nextButton, *openButton, *stopButton;
static NSButton *saveButton, *excludeButton;
static NSString *shownInstance, *shownHistory;
static int64_t shownImage;
static NSData *shownThumbnail, *shownPrevious, *shownNext;
static uint64_t viewGeneration;
static id keyMonitor;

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
- (void)activate:(NSButton *)sender;
- (void)togglePopover:(NSStatusBarButton *)sender;
@end

static PanoraMenuTarget *target;

static void showPreview(NSString *source, NSString *resolution, NSString *hint, NSData *thumbnail) {
    NSMutableArray<NSString *> *details = [NSMutableArray arrayWithCapacity:2];
    if (source.length) [details addObject:source];
    if (resolution.length) [details addObject:resolution];
    metadata.stringValue = [details componentsJoinedByString:@" · "];
    metadata.hidden = details.count == 0;
    if (![shownThumbnail isEqualToData:thumbnail]) {
        [shownThumbnail release];
        shownThumbnail = [thumbnail retain];
        NSImage *image = thumbnail ? [[NSImage alloc] initWithData:thumbnail] : nil;
        previewImage.image = image;
        [image release];
    }
    previewImage.hidden = previewImage.image == nil;
    placeholder.hidden = previewImage.image != nil;
    placeholder.stringValue = hint.length ? hint : @"Preview unavailable";
}

static void showImageActions(BOOL save, BOOL exclude, NSString *instance, NSString *history, int64_t imageID, NSString *feedback) {
    [shownInstance release];
    [shownHistory release];
    shownInstance = [instance retain];
    shownHistory = [history retain];
    shownImage = imageID;
    saveButton.enabled = save;
    excludeButton.enabled = exclude;
    NSString *message = feedback ?: @"";
    if (![imageFeedback.stringValue isEqualToString:message]) {
        imageFeedback.stringValue = message;
        if (message.length) {
            NSAccessibilityPostNotificationWithUserInfo(NSApp, NSAccessibilityAnnouncementRequestedNotification,
                @{NSAccessibilityAnnouncementKey: message, NSAccessibilityPriorityKey: @(NSAccessibilityPriorityMedium)});
        }
    }
}

static void showNeighbor(NSButton *button, NSData **shown, NSData *thumbnail, NSString *symbol, NSString *direction) {
    if (*shown && [*shown isEqualToData:thumbnail]) return;
    [*shown release];
    *shown = [thumbnail retain];
    NSImage *image = thumbnail ? [[NSImage alloc] initWithData:thumbnail] : nil;
    if (image.size.width > 0 && image.size.height > 0) {
        CGFloat scale = MIN(60 / image.size.width, 55 / image.size.height);
        image.size = NSMakeSize(image.size.width * scale, image.size.height * scale);
        button.image = image;
        button.toolTip = [NSString stringWithFormat:@"%@ wallpaper", direction];
    } else {
        button.image = [NSImage imageWithSystemSymbolName:symbol accessibilityDescription:nil];
        button.toolTip = [NSString stringWithFormat:@"%@ wallpaper preview unavailable", direction];
    }
    button.accessibilityHelp = button.toolTip;
    [image release];
}

static void showNeighbors(NSData *previous, NSData *next) {
    showNeighbor(previousButton, &shownPrevious, previous, @"chevron.left", @"Previous");
    showNeighbor(nextButton, &shownNext, next, @"chevron.right", @"Next");
}

@implementation PanoraMenuTarget
- (void)activate:(NSButton *)sender {
    if (sender.tag == PanoraSave || sender.tag == PanoraExclude) {
        if (!sender.enabled || shownImage <= 0) return;
        panoraMenuImageAction((int)sender.tag, viewGeneration, shownInstance.UTF8String, shownHistory.UTF8String, shownImage);
        saveButton.enabled = NO;
        excludeButton.enabled = NO;
        return;
    }
    if (sender.tag == PanoraOpen || sender.tag == PanoraAbout) {
        [popover performClose:nil];
        openPanora(sender.tag == PanoraAbout);
        return;
    }
    if (sender.tag == PanoraStop) {
        [popover performClose:nil];
        NSAlert *alert = [[NSAlert alloc] init];
        alert.messageText = @"Stop the Panora service and close the menu?";
        alert.informativeText = @"The last wallpaper stays in place. Your start-at-login preference is kept.";
        [alert addButtonWithTitle:@"Stop Service & Quit"];
        [alert addButtonWithTitle:@"Cancel"];
        NSModalResponse result = [alert runModal];
        [alert release];
        if (result != NSAlertFirstButtonReturn) return;
        sender.enabled = NO;
    }
    panoraMenuAction((int)sender.tag);
}

- (void)togglePopover:(NSStatusBarButton *)sender {
    if (popover.shown) {
        [popover performClose:sender];
    } else {
        [popover showRelativeToRect:sender.bounds ofView:sender preferredEdge:NSRectEdgeMinY];
    }
}

- (void)popoverWillShow:(NSNotification *)notification {
    viewGeneration = panoraMenuVisibility(1);
    showPreview(nil, nil, @"Loading preview…", nil);
    showImageActions(NO, NO, nil, nil, 0, nil);
    showNeighbors(nil, nil);
    keyMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown handler:^NSEvent *(NSEvent *event) {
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
                NSButton *button = arrow == NSLeftArrowFunctionKey ? previousButton : nextButton;
                if (button.enabled && !event.isARepeat) [self activate:button];
                return nil;
            }
        }
        return event;
    }];
}

- (void)popoverDidShow:(NSNotification *)notification {
    [openButton.window makeFirstResponder:openButton];
}

- (void)popoverWillClose:(NSNotification *)notification {
    viewGeneration = panoraMenuVisibility(0);
    [NSEvent removeMonitor:keyMonitor];
    keyMonitor = nil;
    showNeighbors(nil, nil);
    showPreview(nil, nil, nil, nil);
    showImageActions(NO, NO, nil, nil, 0, nil);
}
@end

static NSButton *actionButton(NSString *title, NSInteger tag) {
    NSButton *button = [NSButton buttonWithTitle:title target:target action:@selector(activate:)];
    button.tag = tag;
    button.accessibilityLabel = title;
    return button;
}

static NSStackView *buttonRow(NSArray<NSButton *> *buttons) {
    NSStackView *row = [NSStackView stackViewWithViews:buttons];
    row.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    row.distribution = NSStackViewDistributionFillEqually;
    row.spacing = 8;
    return row;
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

    popover = [[NSPopover alloc] init];
    popover.behavior = NSPopoverBehaviorTransient;
    popover.delegate = target;
    NSSize contentSize = NSMakeSize(420, 386);
    popover.contentSize = contentSize;
    NSViewController *controller = [[NSViewController alloc] init];
    NSView *content = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, contentSize.width, contentSize.height)];
    controller.view = content;
    popover.contentViewController = controller;
    [controller release];
    [content release];

    statusLabel = [NSTextField labelWithString:@"Panora"];
    statusLabel.font = [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold];
    metadata = [NSTextField labelWithString:@""];
    metadata.textColor = [NSColor secondaryLabelColor];
    metadata.lineBreakMode = NSLineBreakByTruncatingTail;

    NSBox *stage = [[NSBox alloc] init];
    stage.boxType = NSBoxCustom;
    stage.titlePosition = NSNoTitle;
    stage.borderWidth = 0;
    stage.cornerRadius = 8;
    stage.fillColor = [NSColor controlBackgroundColor];
    previewImage = [[NSImageView alloc] init];
    previewImage.imageScaling = NSImageScaleProportionallyUpOrDown;
    [previewImage setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow
                                           forOrientation:NSLayoutConstraintOrientationHorizontal];
    previewImage.accessibilityLabel = @"Current wallpaper preview";
    placeholder = [NSTextField labelWithString:@"Loading preview…"];
    placeholder.textColor = [NSColor secondaryLabelColor];
    placeholder.alignment = NSTextAlignmentCenter;
    previewImage.translatesAutoresizingMaskIntoConstraints = NO;
    placeholder.translatesAutoresizingMaskIntoConstraints = NO;
    NSView *previewStage = stage.contentView;
    [previewStage addSubview:previewImage];
    [previewStage addSubview:placeholder];
    [previewImage release];
    [NSLayoutConstraint activateConstraints:@[
        [previewImage.topAnchor constraintEqualToAnchor:previewStage.topAnchor constant:6],
        [previewImage.bottomAnchor constraintEqualToAnchor:previewStage.bottomAnchor constant:-6],
        [previewImage.leadingAnchor constraintEqualToAnchor:previewStage.leadingAnchor constant:6],
        [previewImage.trailingAnchor constraintEqualToAnchor:previewStage.trailingAnchor constant:-6],
        [placeholder.centerYAnchor constraintEqualToAnchor:previewStage.centerYAnchor],
        [placeholder.centerXAnchor constraintEqualToAnchor:previewStage.centerXAnchor],
        [stage.heightAnchor constraintEqualToConstant:176],
    ]];

    previousButton = actionButton(@"Previous", PanoraPrevious);
    rotationButton = actionButton(@"Pause rotation", PanoraPause);
    nextButton = actionButton(@"Next", PanoraNext);
    stopButton = actionButton(@"Stop Service & Quit…", PanoraStop);
    saveButton = actionButton(@"Save", PanoraSave);
    excludeButton = actionButton(@"Exclude", PanoraExclude);
    saveButton.toolTip = @"Save a full-resolution copy of the current wallpaper";
    excludeButton.toolTip = @"Exclude the current wallpaper from future rotation";
    NSStackView *imageActions = buttonRow(@[saveButton, excludeButton]);
    imageFeedback = [NSTextField wrappingLabelWithString:@""];
    imageFeedback.textColor = NSColor.secondaryLabelColor;
    imageFeedback.maximumNumberOfLines = 2;
    for (NSButton *neighbor in @[previousButton, nextButton]) {
        neighbor.bezelStyle = NSBezelStyleFlexiblePush;
        neighbor.imagePosition = NSImageAbove;
        neighbor.imageScaling = NSImageScaleProportionallyDown;
        [NSLayoutConstraint activateConstraints:@[
            [neighbor.widthAnchor constraintEqualToConstant:78],
            [neighbor.heightAnchor constraintEqualToConstant:96],
        ]];
    }
    NSStackView *previews = [NSStackView stackViewWithViews:@[previousButton, stage, nextButton]];
    previews.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    previews.alignment = NSLayoutAttributeCenterY;
    previews.spacing = 8;
    // A decoded image has an intrinsic width; keep the center sized to
    // the viewport instead of letting its image resize the popover.
    [stage.widthAnchor constraintEqualToConstant:224].active = YES;
    NSStackView *playback = buttonRow(@[rotationButton]);
    openButton = actionButton(@"Open Panora", PanoraOpen);
    NSStackView *appActions = buttonRow(@[openButton, actionButton(@"About Panora", PanoraAbout), stopButton]);
    NSStackView *layout = [NSStackView stackViewWithViews:@[statusLabel, previews, metadata, imageActions, imageFeedback, playback, appActions]];
    [stage release];
    layout.translatesAutoresizingMaskIntoConstraints = NO;
    layout.orientation = NSUserInterfaceLayoutOrientationVertical;
    layout.alignment = NSLayoutAttributeLeading;
    layout.spacing = 7;
    [content addSubview:layout];
    [NSLayoutConstraint activateConstraints:@[
        [layout.topAnchor constraintEqualToAnchor:content.topAnchor constant:12],
        [layout.bottomAnchor constraintLessThanOrEqualToAnchor:content.bottomAnchor constant:-12],
        [layout.leadingAnchor constraintEqualToAnchor:content.leadingAnchor constant:12],
        [layout.trailingAnchor constraintEqualToAnchor:content.trailingAnchor constant:-12],
        [statusLabel.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [previews.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [metadata.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [imageActions.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [imageFeedback.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [imageFeedback.heightAnchor constraintEqualToConstant:33],
        [playback.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
        [appActions.widthAnchor constraintEqualToAnchor:layout.widthAnchor],
    ]];
}

void panoraUpdateMenu(char *text, int previous, int pause, int paused, int next, int stop,
                      uint64_t view, char *source, char *resolution, char *hint, void *data, size_t length,
                      void *previousData, size_t previousLength, void *nextData, size_t nextLength,
                      int save, int exclude, char *instance, char *history, int64_t imageID, char *feedback) {
    NSString *message = [[NSString alloc] initWithUTF8String:text];
    NSString *sourceLabel = [[NSString alloc] initWithUTF8String:source];
    NSString *resolutionLabel = [[NSString alloc] initWithUTF8String:resolution];
    NSString *previewHint = [[NSString alloc] initWithUTF8String:hint];
    NSString *instanceID = [[NSString alloc] initWithUTF8String:instance];
    NSString *historyID = [[NSString alloc] initWithUTF8String:history];
    NSString *feedbackLabel = [[NSString alloc] initWithUTF8String:feedback];
    NSData *thumbnail = length ? [[NSData alloc] initWithBytes:data length:length] : nil;
    NSData *previousThumbnail = previousLength ? [[NSData alloc] initWithBytes:previousData length:previousLength] : nil;
    NSData *nextThumbnail = nextLength ? [[NSData alloc] initWithBytes:nextData length:nextLength] : nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!statusItem) installMenu();
        statusLabel.stringValue = message;
        previousButton.enabled = previous;
        rotationButton.enabled = pause;
        rotationButton.title = paused ? @"Resume rotation" : @"Pause rotation";
        rotationButton.accessibilityLabel = rotationButton.title;
        rotationButton.tag = paused ? PanoraResume : PanoraPause;
        nextButton.enabled = next;
        stopButton.enabled = stop;
        if (popover.shown && view == viewGeneration) {
            showPreview(sourceLabel, resolutionLabel, previewHint, thumbnail);
            showNeighbors(previousThumbnail, nextThumbnail);
            showImageActions(save, exclude, instanceID, historyID, imageID, feedbackLabel);
        }
        [message release];
        [sourceLabel release];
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
        [NSApp stop:nil];
        // Wake the AppKit event loop if it is waiting for an event.
        NSEvent *wake = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
            location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0
            context:nil subtype:0 data1:0 data2:0];
        [NSApp postEvent:wake atStart:YES];
    });
}
