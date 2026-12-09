// Notifications on a Mac: the system's notification center
// (UNUserNotificationCenter), which shows them as the app's (its icon
// and name). It needs an app bundle; the first asks the user's leave.
// Each is "zp.<id>": a replacement reuses its predecessor's. Its buttons
// are a category of their own, registered as they're first used; every
// category asks to hear of a dismissal (a close).
#import <Foundation/Foundation.h>
#import <UserNotifications/UserNotifications.h>
#include "notify_darwin.h"
#include "_cgo_export.h"

static NSString *noteID(uint32_t id) { return [NSString stringWithFormat:@"zp.%u", id]; }

static uint32_t idOf(NSString *s) {
	if (![s hasPrefix:@"zp."]) return 0;
	long long v = [s substringFromIndex:3].longLongValue;
	return v > 0 && v <= UINT32_MAX ? (uint32_t)v : 0;
}

@interface ZPNoteDelegate : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation ZPNoteDelegate
// Shown while the app's in front too, as other desktops do.
- (void)userNotificationCenter:(UNUserNotificationCenter *)c
       willPresentNotification:(UNNotification *)n
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
	done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList |
	     UNNotificationPresentationOptionSound);
}

- (void)userNotificationCenter:(UNUserNotificationCenter *)c
    didReceiveNotificationResponse:(UNNotificationResponse *)r
             withCompletionHandler:(void (^)(void))done {
	uint32_t id = idOf(r.notification.request.identifier);
	NSString *a = r.actionIdentifier;
	if (id) {
		if ([a isEqual:UNNotificationDismissActionIdentifier]) {
			zpMacNoteEvent(id, NULL, 1, 2);
		} else {
			const char *act = [a isEqual:UNNotificationDefaultActionIdentifier] ? "default" : a.UTF8String;
			zpMacNoteEvent(id, (char *)act, 0, 0);
			zpMacNoteEvent(id, NULL, 1, 2); // taken: it's gone, as a desktop closes one after
		}
	}
	done();
}
@end

static ZPNoteDelegate *delegate;
static NSMutableDictionary<NSString *, UNNotificationCategory *> *categories;

// The center, with the delegate (nil: not an app bundle, where asking
// for it would throw).
static UNUserNotificationCenter *center(void) {
	if (!NSBundle.mainBundle.bundleIdentifier) return nil;
	UNUserNotificationCenter *c = UNUserNotificationCenter.currentNotificationCenter;
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		delegate = [ZPNoteDelegate new];
		categories = [NSMutableDictionary new];
		c.delegate = delegate;
	});
	return c;
}

int zp_mac_notify_ok(void) {
	@autoreleasepool {
		return center() != nil;
	}
}

void zp_mac_notify_watch(void) {
	@autoreleasepool {
		center(); // the delegate, for what's chosen
	}
}

// The category for a set of buttons, registered if it's new.
static NSString *categoryFor(UNUserNotificationCenter *c, int n, const char **ids, const char **labels) {
	NSMutableArray *actions = [NSMutableArray array];
	NSMutableString *key = [NSMutableString stringWithString:@"zp"];
	for (int i = 0; i < n; i++) {
		NSString *aid = @(ids[i]), *label = @(labels[i]);
		[actions addObject:[UNNotificationAction actionWithIdentifier:aid
		                                                        title:label
		                                                      options:UNNotificationActionOptionForeground]];
		[key appendFormat:@"\x1f%@\x1e%@", aid, label];
	}
	@synchronized(categories) {
		if (!categories[key]) {
			categories[key] = [UNNotificationCategory categoryWithIdentifier:key
			                                                         actions:actions
			                                               intentIdentifiers:@[]
			                                                         options:UNNotificationCategoryOptionCustomDismissAction];
			[c setNotificationCategories:[NSSet setWithArray:categories.allValues]];
		}
	}
	return key;
}

void zp_mac_notify(uint32_t id, const char *title, const char *body, int n, const char **ids, const char **labels,
                   int urgency) {
	@autoreleasepool {
		UNUserNotificationCenter *c = center();
		if (!c) return;
		UNMutableNotificationContent *m = [UNMutableNotificationContent new];
		m.title = @(title);
		m.body = @(body);
		m.categoryIdentifier = categoryFor(c, n, ids, labels);
		if (urgency == 1) {
			m.interruptionLevel = UNNotificationInterruptionLevelPassive; // low: no sound, no banner on top
		} else {
			m.sound = UNNotificationSound.defaultSound;
		}
		UNNotificationRequest *req = [UNNotificationRequest requestWithIdentifier:noteID(id) content:m trigger:nil];
		[m release];
		// Asked for once (the user's answer is kept); asking again answers
		// at once.
		[c requestAuthorizationWithOptions:UNAuthorizationOptionAlert | UNAuthorizationOptionSound
		                 completionHandler:^(BOOL granted, NSError *err) {
			                 if (granted) [c addNotificationRequest:req withCompletionHandler:nil];
		                 }];
	}
}

void zp_mac_notify_close(uint32_t id) {
	@autoreleasepool {
		UNUserNotificationCenter *c = center();
		if (!c) return;
		NSArray *ids = @[ noteID(id) ];
		[c removePendingNotificationRequestsWithIdentifiers:ids];
		[c removeDeliveredNotificationsWithIdentifiers:ids];
	}
}
