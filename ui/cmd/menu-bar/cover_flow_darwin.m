#import <QuartzCore/QuartzCore.h>
#import "cover_flow.h"
#include "menu.h"

@interface PanoraCoverFlow ()
- (void)refreshHighlights;
@end

@interface PanoraCoverFlowButton : NSButton {
    NSTrackingArea *_tracking;
    BOOL _hovered;
}
@property(nonatomic, readonly) BOOL cardEmphasized;
@end

@implementation PanoraCoverFlowButton
- (BOOL)allowsVibrancy {
    // These controls sit over the wallpaper itself. Keep their fill opaque
    // so an arbitrary image cannot wash out the chevrons or menu glyph.
    return NO;
}

- (BOOL)cardEmphasized {
    return self.enabled && (_hovered || self.window.firstResponder == self);
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    if (_tracking) {
        [self removeTrackingArea:_tracking];
        [_tracking release];
    }
    _tracking = [[NSTrackingArea alloc] initWithRect:NSZeroRect
        options:NSTrackingMouseEnteredAndExited | NSTrackingActiveInKeyWindow | NSTrackingInVisibleRect
        owner:self userInfo:nil];
    [self addTrackingArea:_tracking];
}

- (void)mouseEntered:(NSEvent *)event {
    _hovered = YES;
    [(PanoraCoverFlow *)self.superview refreshHighlights];
}

- (void)mouseExited:(NSEvent *)event {
    _hovered = NO;
    [(PanoraCoverFlow *)self.superview refreshHighlights];
}

- (BOOL)becomeFirstResponder {
    BOOL result = [super becomeFirstResponder];
    dispatch_async(dispatch_get_main_queue(), ^{ [(PanoraCoverFlow *)self.superview refreshHighlights]; });
    return result;
}

- (BOOL)resignFirstResponder {
    BOOL result = [super resignFirstResponder];
    dispatch_async(dispatch_get_main_queue(), ^{ [(PanoraCoverFlow *)self.superview refreshHighlights]; });
    return result;
}

- (void)resetCursorRects {
    [super resetCursorRects];
    if (self.enabled) [self addCursorRect:self.bounds cursor:NSCursor.pointingHandCursor];
}

- (void)keyDown:(NSEvent *)event {
    if ([event.charactersIgnoringModifiers isEqualToString:@"\r"]) {
        if (self.enabled && !event.isARepeat) [self performClick:self];
        return;
    }
    [super keyDown:event];
}

- (void)drawRect:(NSRect)dirtyRect {
    NSPoint center = NSMakePoint(NSMidX(self.bounds), NSMidY(self.bounds));
    NSColor *accent = self.cardEmphasized ? NSColor.controlAccentColor : NSColor.separatorColor;
    if (self.tag == PanoraMore) {
        NSRect badge = NSMakeRect(center.x - 13, center.y - 14, 26, 28);
        NSBezierPath *background = [NSBezierPath bezierPathWithRoundedRect:badge xRadius:7 yRadius:7];
        [NSColor.textBackgroundColor setFill];
        [background fill];
        [accent setStroke];
        background.lineWidth = self.cardEmphasized ? 2 : 1;
        [background stroke];
        [NSColor.labelColor setFill];
        for (NSInteger dot = -1; dot <= 1; dot++) {
            [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(center.x - 1.25, center.y + dot * 4.5 - 1.25, 2.5, 2.5)] fill];
        }
        return;
    }
    CGFloat diameter = self.isHighlighted ? 25 : self.cardEmphasized ? 31 : 28;
    NSRect badge = NSMakeRect(center.x - diameter / 2, center.y - diameter / 2, diameter, diameter);
    NSBezierPath *circle = [NSBezierPath bezierPathWithOvalInRect:badge];
    [NSColor.textBackgroundColor setFill];
    [circle fill];
    [accent setStroke];
    circle.lineWidth = self.cardEmphasized ? 2 : 1;
    [circle stroke];

    CGFloat direction = self.tag == PanoraPrevious ? -1 : 1;
    NSBezierPath *arrow = [NSBezierPath bezierPath];
    [arrow moveToPoint:NSMakePoint(center.x - direction * 2.5, center.y - 4)];
    [arrow lineToPoint:NSMakePoint(center.x + direction * 2, center.y)];
    [arrow lineToPoint:NSMakePoint(center.x - direction * 2.5, center.y + 4)];
    arrow.lineWidth = 1.8;
    arrow.lineCapStyle = NSLineCapStyleRound;
    arrow.lineJoinStyle = NSLineJoinStyleRound;
    [(self.enabled ? NSColor.labelColor : NSColor.disabledControlTextColor) setStroke];
    [arrow stroke];
}

- (void)dealloc {
    if (_tracking) [self removeTrackingArea:_tracking];
    [_tracking release];
    [super dealloc];
}
@end

@interface PanoraCoverFlow () {
    NSView *_art;
    NSTextField *_placeholder;
    CALayer *_left, *_center, *_right;
    CALayer *_leftTint, *_rightTint;
    NSData *_currentData, *_previousData, *_nextData;
    NSString *_history;
    NSInteger _cursor;
    BOOL _hasPrevious, _hasNext;
    PanoraCoverFlowButton *_previousButton, *_nextButton;
    NSButton *_actionsButton;
}
@end

static CALayer *makeCardLayer(CALayer *parent, NSString *gravity) {
    CALayer *card = [CALayer layer];
    card.cornerRadius = 5;
    card.masksToBounds = YES;
    card.contentsGravity = gravity;
    [parent addSublayer:card];
    return card;
}

static void changeImage(CALayer *layer, NSData **stored, NSData *data) {
    if (*stored == data || [*stored isEqualToData:data]) return;
    [*stored release];
    *stored = [data retain];
    NSImage *image = data ? [[NSImage alloc] initWithData:data] : nil;
    layer.contents = image ? (id)[image CGImageForProposedRect:NULL context:nil hints:nil] : nil;
    [image release];
}

static PanoraCoverFlowButton *flowButton(id target, SEL action, NSInteger tag, NSString *label) {
    PanoraCoverFlowButton *button = [[[PanoraCoverFlowButton alloc] initWithFrame:NSZeroRect] autorelease];
    button.bordered = NO;
    button.focusRingType = NSFocusRingTypeNone;
    button.target = target;
    button.action = action;
    button.tag = tag;
    button.accessibilityLabel = label;
    return button;
}

@implementation PanoraCoverFlow
@synthesize previousButton = _previousButton, nextButton = _nextButton, actionsButton = _actionsButton;

- (BOOL)hasPaintedWallpaper {
    return _history.length && _center.contents != nil;
}

- (NSView *)hitTest:(NSPoint)point {
    // AppKit uses the model frames for clicks while the badge moves with
    // the presentation layer. Wait for both to agree before accepting a click.
    if ([_actionsButton.layer animationForKey:@"acceptedWallpaper"]) return nil;
    return [super hitTest:point];
}

- (instancetype)initWithTarget:(id)target action:(SEL)action {
    self = [super initWithFrame:NSZeroRect];
    if (self) {
        self.wantsLayer = YES;
        _art = [[[NSView alloc] initWithFrame:NSZeroRect] autorelease];
        _art.wantsLayer = YES;
        _art.layer.masksToBounds = YES;
        _art.accessibilityRole = NSAccessibilityImageRole;
        _art.accessibilityLabel = @"Current wallpaper preview";
        [self addSubview:_art];

        _left = makeCardLayer(_art.layer, kCAGravityResizeAspectFill);
        _right = makeCardLayer(_art.layer, kCAGravityResizeAspectFill);
        _center = makeCardLayer(_art.layer, kCAGravityResizeAspect);
        // Perspective brings each side card's outside edge forward. Keep
        // their entire surfaces behind the accepted wallpaper.
        _center.zPosition = 80;
        _leftTint = [CALayer layer];
        _rightTint = [CALayer layer];
        [_left addSublayer:_leftTint];
        [_right addSublayer:_rightTint];

        _placeholder = [NSTextField wrappingLabelWithString:@"Loading preview…"];
        _placeholder.textColor = NSColor.secondaryLabelColor;
        _placeholder.alignment = NSTextAlignmentCenter;
        _placeholder.maximumNumberOfLines = 2;
        [self addSubview:_placeholder];

        _previousButton = flowButton(target, action, PanoraPrevious, @"Previous wallpaper");
        _nextButton = flowButton(target, action, PanoraNext, @"Next wallpaper");
        [self addSubview:_previousButton];
        [self addSubview:_nextButton];

        _actionsButton = flowButton(target, action, PanoraMore, @"Wallpaper and app actions");
        _actionsButton.toolTip = @"Wallpaper and app actions";
        [self addSubview:_actionsButton];
        [self reset];
    }
    return self;
}

- (void)setPreviousAvailable:(BOOL)previous nextAvailable:(BOOL)next {
    if (_previousButton.enabled == previous && _nextButton.enabled == next) return;
    _previousButton.enabled = previous;
    _nextButton.enabled = next;
    [self.window invalidateCursorRectsForView:_previousButton];
    [self.window invalidateCursorRectsForView:_nextButton];
    [self refreshHighlights];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    [self refreshHighlights];
}

- (void)refreshHighlights {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    [self.effectiveAppearance performAsCurrentDrawingAppearance:^{
        _center.backgroundColor = NSColor.controlBackgroundColor.CGColor;
        _center.borderColor = NSColor.separatorColor.CGColor;
        _center.borderWidth = 0.5;
        _left.backgroundColor = _right.backgroundColor = [NSColor.labelColor colorWithAlphaComponent:0.09].CGColor;
        _left.borderColor = (_previousButton.cardEmphasized ? NSColor.controlAccentColor : NSColor.separatorColor).CGColor;
        _right.borderColor = (_nextButton.cardEmphasized ? NSColor.controlAccentColor : NSColor.separatorColor).CGColor;
        _left.borderWidth = _previousButton.cardEmphasized ? 2 : 1;
        _right.borderWidth = _nextButton.cardEmphasized ? 2 : 1;
        _leftTint.backgroundColor = [NSColor.windowBackgroundColor colorWithAlphaComponent:_previousButton.cardEmphasized ? 0.04 : 0.19].CGColor;
        _rightTint.backgroundColor = [NSColor.windowBackgroundColor colorWithAlphaComponent:_nextButton.cardEmphasized ? 0.04 : 0.19].CGColor;
    }];
    [CATransaction commit];
    [_previousButton setNeedsDisplay:YES];
    [_nextButton setNeedsDisplay:YES];
    [_actionsButton setNeedsDisplay:YES];
}

- (void)layout {
    [super layout];
    CGFloat width = NSWidth(self.bounds), height = NSHeight(self.bounds);
    CGFloat peek = width * 0.175;
    CGFloat centerWidth = (_hasPrevious || _hasNext) ? width - 2 * peek : width - 20;
    CGFloat centerHeight = height - 8;
    CGFloat sideWidth = width * 0.40, sideHeight = height * 0.72;
    _art.frame = self.bounds;

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    // The left edge of the left card and the right edge of the right card
    // sit closest to the viewer. Use the same short perspective on both sides.
    CATransform3D perspective = CATransform3DIdentity;
    perspective.m34 = -1.0 / 275.0;
    _left.bounds = _right.bounds = CGRectMake(0, 0, sideWidth, sideHeight);
    _left.position = CGPointMake(12 + sideWidth / 2, height / 2);
    _right.position = CGPointMake(width - 12 - sideWidth / 2, height / 2);
    _left.transform = CATransform3DRotate(perspective, 0.68, 0, 1, 0);
    _right.transform = CATransform3DRotate(perspective, -0.68, 0, 1, 0);
    _leftTint.frame = _left.bounds;
    _rightTint.frame = _right.bounds;
    _center.bounds = CGRectMake(0, 0, centerWidth, centerHeight);
    _center.position = CGPointMake(width / 2, height / 2);
    [CATransaction commit];

    CGFloat hitWidth = MAX(peek, 44);
    _previousButton.frame = NSMakeRect(0, height * 0.10, hitWidth, height * 0.80);
    _nextButton.frame = NSMakeRect(width - hitWidth, height * 0.10, hitWidth, height * 0.80);
    _placeholder.frame = NSMakeRect((width - centerWidth) / 2 + 10, height / 2 - 9, centerWidth - 20, 18);
    _actionsButton.frame = NSMakeRect((width + centerWidth) / 2 - 37, height - 37, 30, 30);
}

- (void)animateFromDirection:(NSInteger)direction {
    if (NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) return;
    CGFloat peek = NSWidth(self.bounds) * 0.175;
    CATransform3D tilt = CATransform3DIdentity;
    tilt.m34 = -1.0 / 350.0;
    tilt = CATransform3DScale(CATransform3DRotate(tilt, direction * 0.42, 0, 1, 0), 0.78, 0.78, 1);
    CABasicAnimation *turn = [CABasicAnimation animationWithKeyPath:@"transform"];
    turn.fromValue = [NSValue valueWithCATransform3D:tilt];
    turn.toValue = [NSValue valueWithCATransform3D:CATransform3DIdentity];
    CABasicAnimation *slide = [CABasicAnimation animationWithKeyPath:@"position.x"];
    slide.fromValue = @(_center.position.x + direction * peek);
    slide.toValue = @(_center.position.x);
    CAAnimationGroup *reveal = [CAAnimationGroup animation];
    reveal.animations = @[turn, slide];
    reveal.duration = turn.duration = slide.duration = 0.28;
    reveal.timingFunction = [CAMediaTimingFunction functionWithControlPoints:0.22 :0.61 :0.36 :1.0];
    [_center addAnimation:reveal forKey:@"acceptedWallpaper"];

    // Keep the badge inside the incoming card without tilting the glyph.
    CALayer *badge = _actionsButton.layer;
    CGPoint button = badge.position;
    CGFloat insetX = NSMidX(_actionsButton.frame) - _center.position.x;
    CGFloat insetY = NSMidY(_actionsButton.frame) - _center.position.y;
    CABasicAnimation *follow = [CABasicAnimation animationWithKeyPath:@"position"];
    follow.fromValue = [NSValue valueWithPoint:NSMakePoint(button.x + direction * peek - 0.22 * insetX,
                                                          button.y - 0.22 * insetY)];
    follow.toValue = [NSValue valueWithPoint:button];
    follow.duration = reveal.duration;
    follow.timingFunction = reveal.timingFunction;
    [badge addAnimation:follow forKey:@"acceptedWallpaper"];
}

- (void)showCurrent:(NSData *)current previous:(NSData *)previous next:(NSData *)next
            history:(NSString *)history cursor:(NSInteger)cursor loading:(BOOL)loading hint:(NSString *)hint {
    // A refresh for the same History entry never restarts its transition.
    BOOL changed = history.length && ![_history isEqualToString:history];
    BOOL animate = changed && _history.length && _center.contents && current.length;
    NSInteger direction = cursor < _cursor ? -1 : 1;
    if (!loading) {
        [_history release];
        _history = [history copy];
        _cursor = cursor;
    }
    BOOL hasPrevious = history.length && cursor > 0;
    BOOL hasNext = history.length || _nextButton.enabled;
    if (_hasPrevious != hasPrevious || _hasNext != hasNext) [self setNeedsLayout:YES];
    _hasPrevious = hasPrevious;
    _hasNext = hasNext;
    _previousButton.hidden = !_hasPrevious;
    _nextButton.hidden = !_hasNext;
    _previousButton.toolTip = previous.length ? @"Previous wallpaper (←)" : @"Previous wallpaper (←). Preview unavailable.";
    _nextButton.toolTip = next.length ? @"Next wallpaper (→)" : @"Next wallpaper (→). Preview unavailable.";
    _previousButton.accessibilityHelp = _previousButton.toolTip;
    _nextButton.accessibilityHelp = _nextButton.toolTip;

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    changeImage(_center, &_currentData, current);
    changeImage(_left, &_previousData, previous);
    changeImage(_right, &_nextData, next);
    _left.hidden = !_hasPrevious;
    _right.hidden = !_hasNext;
    _leftTint.hidden = _left.contents == nil;
    _rightTint.hidden = _right.contents == nil;
    [CATransaction commit];
    _placeholder.hidden = _center.contents != nil;
    _art.accessibilityElement = _placeholder.hidden;
    _placeholder.stringValue = hint.length ? hint : @"Preview unavailable";
    if (animate) {
        [self layoutSubtreeIfNeeded];
        [self animateFromDirection:direction];
    }
}

- (void)reset {
    [_center removeAllAnimations];
    [_actionsButton.layer removeAnimationForKey:@"acceptedWallpaper"];
    [self setPreviousAvailable:NO nextAvailable:NO];
    [self showCurrent:nil previous:nil next:nil history:nil cursor:0 loading:NO hint:@"Loading preview…"];
    [self refreshHighlights];
}

- (void)dealloc {
    [_currentData release];
    [_previousData release];
    [_nextData release];
    [_history release];
    [super dealloc];
}
@end
