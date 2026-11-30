#import <Cocoa/Cocoa.h>

@interface PanoraCoverFlow : NSView
@property(nonatomic, readonly) NSButton *previousButton;
@property(nonatomic, readonly) NSButton *nextButton;
@property(nonatomic, readonly) NSButton *actionsButton;
@property(nonatomic, readonly) BOOL hasPaintedWallpaper;
- (instancetype)initWithTarget:(id)target action:(SEL)action;
- (void)setPreviousAvailable:(BOOL)previous nextAvailable:(BOOL)next;
- (void)showCurrent:(NSData *)current previous:(NSData *)previous next:(NSData *)next
            history:(NSString *)history cursor:(NSInteger)cursor loading:(BOOL)loading hint:(NSString *)hint;
- (void)reset;
@end
