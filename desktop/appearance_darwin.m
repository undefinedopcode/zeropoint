// macOS's appearance: light or dark and the accent, from the global
// preferences (safe from any thread, unlike NSApp's appearance), and
// whether to increase contrast or reduce motion, from NSWorkspace; and
// notice of their changes, which come through the main thread's run
// loop (the app's event loop).
#import <AppKit/AppKit.h>
#include "appearance_darwin.h"

int zp_mac_dark(void) {
	CFPreferencesAppSynchronize(kCFPreferencesAnyApplication);
	CFPropertyListRef v = CFPreferencesCopyAppValue(CFSTR("AppleInterfaceStyle"), kCFPreferencesAnyApplication);
	int dark = v && CFGetTypeID(v) == CFStringGetTypeID() &&
	           CFStringCompare((CFStringRef)v, CFSTR("Dark"), kCFCompareCaseInsensitive) == kCFCompareEqualTo;
	if (v) CFRelease(v);
	return dark;
}

int zp_mac_accent(void) {
	Boolean ok = false;
	CFIndex v = CFPreferencesGetAppIntegerValue(CFSTR("AppleAccentColor"), kCFPreferencesAnyApplication, &ok);
	return ok ? (int)v : ZP_MAC_ACCENT_NONE;
}

void zp_mac_colors(int dark, double *rgba) {
	@autoreleasepool {
		NSAppearance *ap = [NSAppearance appearanceNamed:dark ? NSAppearanceNameDarkAqua : NSAppearanceNameAqua];
		// (A drawing appearance is the current thread's own: safe here.)
		[ap performAsCurrentDrawingAppearance:^{
			NSColor *cs[ZP_MAC_COLORS] = {
				NSColor.windowBackgroundColor, NSColor.labelColor, NSColor.secondaryLabelColor, NSColor.separatorColor,
				NSColor.controlAccentColor, NSColor.systemRedColor, NSColor.selectedContentBackgroundColor,
			};
			for (int i = 0; i < ZP_MAC_COLORS; i++) {
				NSColor *c = [cs[i] colorUsingColorSpace:NSColorSpace.sRGBColorSpace];
				double *o = rgba + 4 * i;
				if (c) o[0] = c.redComponent, o[1] = c.greenComponent, o[2] = c.blueComponent, o[3] = c.alphaComponent;
				else o[0] = o[1] = o[2] = o[3] = 0;
			}
		}];
	}
}

int zp_mac_contrast(void) { return NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast; }
int zp_mac_reduce_motion(void) { return NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion; }

static void changed(CFNotificationCenterRef c, void *observer, CFNotificationName name, const void *object,
                    CFDictionaryRef info) {
	zpMacAppearanceChanged();
}

// The distributed notifications the system posts as they change.
static CFStringRef names[] = {
	CFSTR("AppleInterfaceThemeChangedNotification"),   // light, dark
	CFSTR("AppleColorPreferencesChangedNotification"), // the accent
	CFSTR("AppleAquaColorVariantChanged"),
};

static id workspace_observer;

void zp_mac_watch(void) {
	@autoreleasepool {
		CFNotificationCenterRef dc = CFNotificationCenterGetDistributedCenter();
		for (size_t i = 0; i < sizeof names / sizeof names[0]; i++) {
			CFNotificationCenterAddObserver(dc, (const void *)changed, changed, names[i], NULL,
			                                CFNotificationSuspensionBehaviorDeliverImmediately);
		}
		workspace_observer = [[NSWorkspace.sharedWorkspace.notificationCenter
		    addObserverForName:NSWorkspaceAccessibilityDisplayOptionsDidChangeNotification
		                object:nil
		                 queue:nil
		            usingBlock:^(NSNotification *n) {
			            zpMacAppearanceChanged();
		            }] retain];
	}
}
