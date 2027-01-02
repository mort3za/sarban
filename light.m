// Blinks the Caps Lock light of the built-in keyboard. It does not change Caps Lock.
//
// Based on pi-caps-blink, https://github.com/bstncartwright/pi-caps-blink
//
// MIT License
//
// Copyright (c) 2026 Boston Cartwright
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

#import <Foundation/Foundation.h>
#import <IOKit/hidsystem/IOHIDEventSystemClient.h>
#import <IOKit/hidsystem/IOHIDServiceClient.h>
#import "native.h"

// Not in the public headers. Type 2 only looks on, so it needs no permission.
extern IOHIDEventSystemClientRef IOHIDEventSystemClientCreateWithType(CFAllocatorRef allocator, uint32_t type, CFDictionaryRef attributes);

// Milliseconds: on, off, on, off…
static NSDictionary<NSString *, NSArray<NSNumber *> *> *patterns(void) {
  return @{@"busy": @[@400, @1600], @"waiting": @[@120, @140, @120, @1020]};
}

static dispatch_queue_t lightQueue(void) {
  static dispatch_queue_t queue;
  static dispatch_once_t once;
  dispatch_once(&once, ^{ queue = dispatch_queue_create("com.mort3za.sarban.light", DISPATCH_QUEUE_SERIAL); });
  return queue;
}

// setLight sets the light to On, Off or Auto; Auto shows Caps Lock again. Without a value, it
// only looks for the keyboard. It returns NO if this Mac has no such light.
static BOOL setLight(NSString *value) {
  static IOHIDEventSystemClientRef client;
  if (!client) client = IOHIDEventSystemClientCreateWithType(kCFAllocatorDefault, 2, NULL);
  if (!client) return NO;
  BOOL found = NO;
  for (id item in CFBridgingRelease(IOHIDEventSystemClientCopyServices(client))) {
    IOHIDServiceClientRef service = (__bridge IOHIDServiceClientRef)item;
    if (!IOHIDServiceClientConformsTo(service, 1, 6)) continue; // generic desktop, keyboard
    if (![CFBridgingRelease(IOHIDServiceClientCopyProperty(service, CFSTR("Built-In"))) boolValue]) continue;
    found = YES;
    if (value) IOHIDServiceClientSetProperty(service, CFSTR("HIDCapsLockLED"), (__bridge CFStringRef)value);
  }
  return found;
}

// Only on lightQueue.
static NSString *lightMode = @"";
static NSInteger lightRound; // a change of the mode stops the steps of the old round
static id<NSObject> lightActivity;

static void step(NSArray<NSNumber *> *pattern, NSUInteger i, NSInteger round) {
  if (round != lightRound) return;
  setLight(i % 2 ? @"Off" : @"On");
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, pattern[i].longLongValue * NSEC_PER_MSEC), lightQueue(), ^{
    step(pattern, (i + 1) % pattern.count, round);
  });
}

static void changeLight(NSString *mode) {
  if ([mode isEqual:lightMode]) return;
  lightMode = mode;
  lightRound++;
  NSArray *pattern = patterns()[mode];
  // Without this, macOS slows the steps down when the window is closed. The Mac can still sleep.
  if (pattern && !lightActivity) {
    lightActivity = [NSProcessInfo.processInfo beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep reason:@"Blink the Caps Lock light"];
  } else if (!pattern && lightActivity) {
    [NSProcessInfo.processInfo endActivity:lightActivity];
    lightActivity = nil;
  }
  if (pattern) step(pattern, 0, lightRound);
  else setLight(@"Auto");
}

int nativeHasLight(void) {
  if (@available(macOS 26, *)) {
    __block BOOL found;
    dispatch_sync(lightQueue(), ^{ found = setLight(nil); });
    return found;
  }
  return 0;
}

void nativeLight(const char *mode) {
  if (@available(macOS 26, *)) {
    NSString *text = @(mode);
    // It waits, so the light is normal again before the app quits.
    dispatch_sync(lightQueue(), ^{ changeLight(text); });
  }
}
