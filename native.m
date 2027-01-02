#import <Cocoa/Cocoa.h>
#import <UserNotifications/UserNotifications.h>
#import <objc/runtime.h>
#import "native.h"

// Implemented in native.go.
extern void goOpenChat(char *id);
extern void goMenuAction(char *name);

// Only 5 frames per second: macOS copies each one to the menu bar of every screen.
static const NSInteger loopFrames = 16;
static const double loopSeconds = 3.2;

static NSColor *waitingColor(void) { return [NSColor colorWithSRGBRed:1.0 green:0.78 blue:0.12 alpha:1]; }

// The icon is a small board with three columns. Working: the columns move. They have
// the text color: blue is not visible on a blue menu bar. Waiting: a yellow sign
// with "!". The numbers count the chats. Muted: a crossed-out bell at the end. t goes from 0 to 1 in one loop of the
// animation.
NSImage *deckIcon(NSInteger waiting, NSInteger busy, BOOL muted, double t) {
  NSFont *font = [NSFont monospacedDigitSystemFontOfSize:12 weight:NSFontWeightSemibold];
  NSString *waitingText = @(waiting).stringValue, *busyText = @(busy).stringValue;
  NSDictionary *measure = @{NSFontAttributeName: font};
  BOOL calm = waiting == 0 && busy == 0;
  CGFloat width = 0;
  if (waiting > 0) width += 17 + 3 + ceil([waitingText sizeWithAttributes:measure].width);
  if (waiting > 0 && busy > 0) width += 7;
  if (busy > 0) width += 15 + 4 + ceil([busyText sizeWithAttributes:measure].width);
  if (calm) width = 15;
  NSImage *bell = muted ? [NSImage imageWithSystemSymbolName:@"bell.slash.fill" accessibilityDescription:nil] : nil;
  bell = [bell imageWithSymbolConfiguration:[NSImageSymbolConfiguration configurationWithPointSize:11 weight:NSFontWeightMedium]];
  CGFloat bellX = width + 5;
  if (bell) width = bellX + ceil(bell.size.width);

  NSImage *image = [NSImage imageWithSize:NSMakeSize(width, 18) flipped:NO drawingHandler:^BOOL(NSRect rect) {
    NSDictionary *text = @{NSFontAttributeName: font, NSForegroundColorAttributeName: NSColor.labelColor};
    CGFloat x = 0;
    if (waiting > 0) {
      double pulse = 0.5 + 0.5 * sin(t * 2 * M_PI * 2);
      CGFloat grow = 1.0 * pulse;
      NSBezierPath *sign = [NSBezierPath bezierPathWithRoundedRect:NSMakeRect(x + 1.5 - grow / 2, 2 - grow / 2, 14 + grow, 14 + grow) xRadius:4.5 yRadius:4.5];
      [[waitingColor() colorWithAlphaComponent:0.7 + 0.3 * pulse] setFill];
      [sign fill];
      [[NSColor colorWithSRGBRed:0.16 green:0.12 blue:0 alpha:1] setFill];
      [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(x + 7.5, 7.6, 2, 5.6) xRadius:1 yRadius:1] fill];
      [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(x + 7.4, 4.4, 2.2, 2.2)] fill];
      x += 17 + 3;
      [waitingText drawAtPoint:NSMakePoint(x, 1.5) withAttributes:text];
      x += ceil([waitingText sizeWithAttributes:measure].width) + 7;
    }
    if (busy > 0 || calm) {
      static const CGFloat rest[3] = {12, 7, 9.5};
      [(calm ? NSColor.blackColor : NSColor.labelColor) setFill];
      for (int i = 0; i < 3; i++) {
        CGFloat h = calm ? rest[i] : 8.5 + 4.5 * sin(t * 2 * M_PI * 3 - i * 1.1);
        // The columns hang from the top, as on a board.
        [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(x + 1 + i * 4.75, 15.5 - h, 3.5, h) xRadius:1.4 yRadius:1.4] fill];
      }
      x += 15 + 4;
      if (busy > 0) [busyText drawAtPoint:NSMakePoint(x, 1.5) withAttributes:text];
    }
    if (bell) {
      // The color is set here, because it depends on the menu bar.
      NSImageSymbolConfiguration *color = [NSImageSymbolConfiguration configurationWithPaletteColors:@[calm ? NSColor.blackColor : NSColor.labelColor]];
      NSSize size = bell.size;
      [[bell imageWithSymbolConfiguration:[bell.symbolConfiguration configurationByApplyingConfiguration:color]] drawInRect:NSMakeRect(bellX, (18 - size.height) / 2, size.width, size.height)];
    }
    return YES;
  }];
  image.template = calm; // macOS picks black or white
  return image;
}

static NSString *countText(NSInteger waiting, NSInteger busy, NSInteger idle) {
  return [NSString stringWithFormat:@"%ld need%@ you, %ld working, %ld idle", waiting, waiting == 1 ? @"s" : @"", busy, idle];
}

@interface Deck : NSObject <NSMenuDelegate, UNUserNotificationCenterDelegate>
@property(strong) NSStatusItem *item;
@property(strong) NSDictionary *state;
@property(strong) NSTimer *timer;
@property(strong) NSMutableDictionary<NSNumber *, NSImage *> *frames; // of the current counts
@property NSInteger frame;
@end

@implementation Deck

- (NSInteger)count:(NSString *)status {
  NSInteger n = 0;
  for (NSDictionary *chat in self.state[@"chats"]) n += [chat[@"status"] isEqual:status];
  return n;
}

- (void)update:(NSDictionary *)state {
  self.state = state;
  if (![state[@"menuBar"] boolValue]) {
    [self.timer invalidate];
    self.timer = nil;
    if (self.item) [NSStatusBar.systemStatusBar removeStatusItem:self.item];
    self.item = nil;
    return;
  }
  if (!self.item) {
    self.item = [NSStatusBar.systemStatusBar statusItemWithLength:NSVariableStatusItemLength];
    self.item.autosaveName = @"sarban";
    self.item.menu = [NSMenu new];
    self.item.menu.delegate = self;
    self.item.menu.autoenablesItems = NO;
  }
  NSInteger waiting = [self count:@"waiting"], busy = [self count:@"busy"];
  BOOL animate = waiting + busy > 0 && !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
  if (animate && !self.timer) {
    self.timer = [NSTimer timerWithTimeInterval:loopSeconds / loopFrames target:self selector:@selector(draw) userInfo:nil repeats:YES];
    self.timer.tolerance = 0.03;
    [NSRunLoop.mainRunLoop addTimer:self.timer forMode:NSRunLoopCommonModes];
  } else if (!animate) {
    [self.timer invalidate];
    self.timer = nil;
  }
  self.frames = [NSMutableDictionary dictionary];
  NSString *text = countText(waiting, busy, [self count:@"idle"]);
  if ([state[@"muted"] boolValue]) text = [text stringByAppendingString:@", muted"];
  self.item.button.toolTip = [@"Sarban: " stringByAppendingString:text];
  self.item.button.accessibilityLabel = self.item.button.toolTip;
  [self draw];
}

- (void)draw {
  self.frame = self.timer ? (self.frame + 1) % loopFrames : 0;
  NSImage *image = self.frames[@(self.frame)];
  if (!image) {
    image = deckIcon([self count:@"waiting"], [self count:@"busy"], [self.state[@"muted"] boolValue], (double)self.frame / loopFrames + 0.1);
    self.frames[@(self.frame)] = image;
  }
  self.item.button.image = image;
}

- (NSMenuItem *)add:(NSString *)title action:(SEL)action value:(NSString *)value to:(NSMenu *)menu {
  NSMenuItem *item = [menu addItemWithTitle:title action:action keyEquivalent:@""];
  item.target = self;
  item.representedObject = value;
  return item;
}

- (void)menuNeedsUpdate:(NSMenu *)menu {
  [menu removeAllItems];
  NSArray *groups = @[@[@"waiting", @"Needs you", waitingColor()], @[@"busy", @"Working", NSColor.systemBlueColor], @[@"idle", @"Idle", NSColor.tertiaryLabelColor]];
  for (NSArray *group in groups) {
    NSInteger total = [self count:group[0]], shown = 0;
    if (total == 0) continue;
    [menu addItem:[NSMenuItem sectionHeaderWithTitle:[NSString stringWithFormat:@"%@ (%ld)", group[1], total]]];
    for (NSDictionary *chat in self.state[@"chats"]) {
      if (![chat[@"status"] isEqual:group[0]]) continue;
      if (++shown > 8) {
        [self add:[NSString stringWithFormat:@"%ld more…", total - 8] action:@selector(run:) value:@"show" to:menu];
        break;
      }
      NSString *title = chat[@"title"];
      if (title.length > 60) title = [[title substringToIndex:[title rangeOfComposedCharacterSequenceAtIndex:58].location] stringByAppendingString:@"…"];
      NSMenuItem *item = [self add:title action:@selector(open:) value:chat[@"id"] to:menu];
      NSColor *color = group[2];
      item.image = [NSImage imageWithSize:NSMakeSize(10, 10) flipped:NO drawingHandler:^BOOL(NSRect r) {
        [color setFill];
        [[NSBezierPath bezierPathWithOvalInRect:NSInsetRect(r, 1, 1)] fill];
        return YES;
      }];
      item.toolTip = [NSString stringWithFormat:@"%@\nOpens in %@", chat[@"project"], [chat[@"source"] isEqual:@"paseo"] ? @"Paseo" : @"VS Code"];
    }
  }
  if (menu.numberOfItems == 0) [self add:@"No open chats" action:nil value:nil to:menu].enabled = NO;
  [menu addItem:NSMenuItem.separatorItem];
  [self add:@"Mute all signals" action:@selector(run:) value:@"mute" to:menu].state = [self.state[@"muted"] boolValue] ? NSControlStateValueOn : NSControlStateValueOff;
  [self add:@"Show Sarban" action:@selector(run:) value:@"show" to:menu];
  [self add:@"Settings…" action:@selector(run:) value:@"settings" to:menu];
  [self add:@"About Sarban" action:@selector(run:) value:@"about" to:menu];
  [self add:@"What's New" action:@selector(run:) value:@"news" to:menu];
  [self add:@"Check for Updates…" action:@selector(run:) value:@"updates" to:menu];
  [menu addItem:NSMenuItem.separatorItem];
  [self add:@"Quit Sarban" action:@selector(run:) value:@"quit" to:menu];
}

// The menu "Sarban" at the top of the screen comes from Wails, without these items.
- (void)extendAppMenu {
  NSMenu *menu = NSApp.mainMenu.itemArray.firstObject.submenu;
  NSArray *items = @[@[@"About Sarban", @"about"], @[@"What's New", @"news"], @[@"Check for Updates…", @"updates"]];
  [menu insertItem:NSMenuItem.separatorItem atIndex:0];
  for (NSArray *item in items.reverseObjectEnumerator) {
    NSMenuItem *added = [menu insertItemWithTitle:item[0] action:@selector(run:) keyEquivalent:@"" atIndex:0];
    added.target = self;
    added.representedObject = item[1];
  }
}

- (void)open:(NSMenuItem *)item { goOpenChat((char *)[item.representedObject UTF8String]); }
- (void)run:(NSMenuItem *)item { goMenuAction((char *)[item.representedObject UTF8String]); }

- (void)userNotificationCenter:(UNUserNotificationCenter *)center willPresentNotification:(UNNotification *)n withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
  done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList);
}

- (void)userNotificationCenter:(UNUserNotificationCenter *)center didReceiveNotificationResponse:(UNNotificationResponse *)r withCompletionHandler:(void (^)(void))done {
  NSString *chat = r.notification.request.content.userInfo[@"chat"];
  if ([r.actionIdentifier isEqual:UNNotificationDefaultActionIdentifier] && chat.length) goOpenChat((char *)chat.UTF8String);
  done();
}

@end

static Deck *deck;

static BOOL reopen(id self, SEL command, NSApplication *app, BOOL hasWindows) {
  goMenuAction("show");
  return NO;
}

void nativeStart(void) {
  dispatch_async(dispatch_get_main_queue(), ^{
    deck = [Deck new];
    [deck extendAppMenu];
    // A click on the Dock icon shows the window again. Wails does not do this.
    class_addMethod([NSApp.delegate class], @selector(applicationShouldHandleReopen:hasVisibleWindows:), (IMP)reopen, "c@:@c");
    id delegate = NSApp.delegate;
    NSApp.delegate = nil; // AppKit checks for optional methods only when the delegate is set
    NSApp.delegate = delegate;
    if (NSBundle.mainBundle.bundleIdentifier) UNUserNotificationCenter.currentNotificationCenter.delegate = deck;
  });
}

void nativeUpdate(const char *json) {
  NSData *data = [NSData dataWithBytes:json length:strlen(json)];
  dispatch_async(dispatch_get_main_queue(), ^{
    NSDictionary *state = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
    if (state) [deck update:state];
  });
}

void nativeNotify(const char *chat, const char *title, const char *subtitle, const char *body) {
  if (!NSBundle.mainBundle.bundleIdentifier) return; // "go run" has no bundle
  UNMutableNotificationContent *content = [UNMutableNotificationContent new];
  content.title = @(title);
  content.subtitle = @(subtitle);
  content.body = @(body);
  content.userInfo = @{@"chat": @(chat)};
  content.threadIdentifier = @(chat);
  // One notification for each chat: a new one replaces the old one.
  UNNotificationRequest *request = [UNNotificationRequest requestWithIdentifier:@(chat) content:content trigger:nil];
  UNUserNotificationCenter *center = UNUserNotificationCenter.currentNotificationCenter;
  [center requestAuthorizationWithOptions:UNAuthorizationOptionAlert completionHandler:^(BOOL granted, NSError *error) {
    if (granted) [center addNotificationRequest:request withCompletionHandler:nil];
    else NSLog(@"notifications are off: %@", error);
  }];
}
