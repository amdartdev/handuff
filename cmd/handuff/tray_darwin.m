//go:build darwin && cgo

#import <AppKit/AppKit.h>
#include <stdlib.h>
#include <string.h>
#include "_cgo_export.h"

@interface HanduffMenu : NSObject <NSMenuDelegate> {
    uintptr_t handle;
    NSString *receivingAgent;
}
- (instancetype)initWithHandle:(uintptr_t)goHandle;
@end

static NSString *takeGoString(char *text) {
    NSString *value = [NSString stringWithUTF8String:text];
    free(text);
    return value ?: @"";
}

@implementation HanduffMenu
- (instancetype)initWithHandle:(uintptr_t)goHandle {
    self = [super init];
    if (self != nil) {
        handle = goHandle;
    }
    return self;
}

- (void)dealloc {
    [receivingAgent release];
    [super dealloc];
}

- (void)menuNeedsUpdate:(NSMenu *)menu {
    [menu removeAllItems];
    NSString *status = takeGoString(handuffMenuStatus(handle));
    for (NSString *line in [status componentsSeparatedByString:@"\n"]) {
        NSMenuItem *item = [menu addItemWithTitle:line action:nil keyEquivalent:@""];
        [item setEnabled:NO];
    }

    [menu addItem:[NSMenuItem separatorItem]];
    [receivingAgent release];
    receivingAgent = [takeGoString(handuffMenuTarget(handle)) retain];
    BOOL copying = handuffMenuIsCopying(handle) != 0;
    NSString *copyTitle = copying ? @"Preparing handoff…" :
        [@"Copy handoff for " stringByAppendingString:receivingAgent];
    NSMenuItem *copyItem = [menu addItemWithTitle:copyTitle action:@selector(copyHandoff:) keyEquivalent:@""];
    [copyItem setTarget:self];
    [copyItem setEnabled:!copying];

    NSString *providersRaw = takeGoString(handuffMenuProviders(handle));
    if ([providersRaw length] > 0) {
        NSMenuItem *toItem = [menu addItemWithTitle:@"Copy handoff to" action:nil keyEquivalent:@""];
        [toItem setEnabled:!copying];
        NSMenu *sub = [[[NSMenu alloc] initWithTitle:@"Copy handoff to"] autorelease];
        [sub setAutoenablesItems:NO];
        for (NSString *row in [providersRaw componentsSeparatedByString:@"\n"]) {
            NSArray<NSString *> *parts = [row componentsSeparatedByString:@"\t"];
            if ([parts count] == 2) {
                NSMenuItem *pItem = [sub addItemWithTitle:parts[1] action:@selector(copyHandoffTo:) keyEquivalent:@""];
                [pItem setTarget:self];
                [pItem setRepresentedObject:parts[0]];
                [pItem setEnabled:!copying];
            }
        }
        [menu setSubmenu:sub forItem:toItem];
    }

    [menu addItem:[NSMenuItem separatorItem]];
    NSMenuItem *quit = [menu addItemWithTitle:@"Quit Handuff" action:@selector(quit:) keyEquivalent:@"q"];
    [quit setTarget:self];
}

- (void)copyHandoff:(id)sender {
    char *target = strdup([receivingAgent UTF8String]);
    if (target != NULL) {
        handuffMenuCopy(handle, target);
        free(target);
    }
}

- (void)copyHandoffTo:(id)sender {
    NSString *providerID = [(NSMenuItem *)sender representedObject];
    if (providerID == nil) {
        return;
    }
    char *target = strdup([providerID UTF8String]);
    if (target != NULL) {
        handuffMenuCopy(handle, target);
        free(target);
    }
}

- (void)quit:(id)sender {
    [NSApp stop:nil];
    // Wake the run loop even if AppKit just finished tracking the menu.
    NSEvent *event = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
        location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0
        context:nil subtype:0 data1:0 data2:0];
    [NSApp postEvent:event atStart:YES];
}
@end

int runHanduffMenu(uintptr_t handle) {
    @autoreleasepool {
        NSApplication *application = [NSApplication sharedApplication];
        if (![application setActivationPolicy:NSApplicationActivationPolicyAccessory]) {
            return 0;
        }
        NSStatusItem *item = [[[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength] retain];
        if ([item button] == nil) {
            if (item != nil) {
                [[NSStatusBar systemStatusBar] removeStatusItem:item];
            }
            [item release];
            return 0;
        }
        [[item button] setTitle:@"Handuff"];
        HanduffMenu *controller = [[HanduffMenu alloc] initWithHandle:handle];
        NSMenu *menu = [[NSMenu alloc] initWithTitle:@"Handuff"];
        [menu setAutoenablesItems:NO];
        [menu setDelegate:controller];
        [item setMenu:menu];
        [application run];
        [menu setDelegate:nil];
        [[NSStatusBar systemStatusBar] removeStatusItem:item];
        [item release];
        [menu release];
        [controller release];
        return 1;
    }
}
