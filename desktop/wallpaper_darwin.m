// The Mac's wallpaper, for its color. NSWorkspace says which image it
// is (the space showing's), but for an aerial (a video) or one drawn
// live (Sequoia's) it says the stock DefaultDesktop.heic. Then the
// wallpaper's settings say which, for the space showing, and there's a
// still of it: the aerial's, or the extension drawing it's thumbnail.
// (None of that is documented, and which space is showing is a private
// call: where they fail, NSWorkspace's answer stands.) No screen's
// captured: that would need permission.
#import <AppKit/AppKit.h>
#import <ImageIO/ImageIO.h>
#include <dlfcn.h>
#include "wallpaper_darwin.h"
#include "appearance_darwin.h"

static NSString *wallpaperDir(void) {
	return [NSHomeDirectory() stringByAppendingPathComponent:@"Library/Application Support/com.apple.wallpaper"];
}

// The space showing on a display (its UUID, or nil for the main one),
// as the wallpaper's settings know it: a UUID ("" the first space), nil
// where it can't be told. Which space is showing isn't public: SkyLight's
// CGSManagedDisplayGetCurrentSpace / CGSGetActiveSpace say its number,
// looked up at run time (so their going away only loses spaces), and
// com.apple.spaces.plist lists each number's UUID. (Its "Current Space"
// is written late, so isn't used.)
typedef int (*cgsConnFn)(void);
typedef uint64_t (*cgsActiveFn)(int);
typedef uint64_t (*cgsDisplaySpaceFn)(int, CFStringRef);

static NSString *spaceShowing(NSString *displayUUID) {
	static cgsConnFn conn;
	static cgsActiveFn active;
	static cgsDisplaySpaceFn onDisplay;
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		conn = (cgsConnFn)dlsym(RTLD_DEFAULT, "CGSMainConnectionID");
		active = (cgsActiveFn)dlsym(RTLD_DEFAULT, "CGSGetActiveSpace");
		onDisplay = (cgsDisplaySpaceFn)dlsym(RTLD_DEFAULT, "CGSManagedDisplayGetCurrentSpace");
	});
	if (!conn) return nil;
	int cid = conn();
	uint64_t id = 0;
	if (onDisplay && displayUUID) id = onDisplay(cid, (CFStringRef)displayUUID);
	if (!id && active) id = active(cid);
	if (!id) return nil;
	NSString *prefs = [NSHomeDirectory() stringByAppendingPathComponent:@"Library/Preferences/com.apple.spaces.plist"];
	NSDictionary *d = [NSDictionary dictionaryWithContentsOfFile:prefs];
	NSArray *monitors = d[@"SpacesDisplayConfiguration"][@"Management Data"][@"Monitors"];
	if (![monitors isKindOfClass:NSArray.class]) return nil;
	for (NSDictionary *m in monitors) {
		if (![m isKindOfClass:NSDictionary.class]) continue;
		NSArray *spaces = m[@"Spaces"];
		if (![spaces isKindOfClass:NSArray.class]) continue;
		for (NSDictionary *sp in spaces) {
			if (![sp isKindOfClass:NSDictionary.class]) continue;
			NSNumber *n = sp[@"ManagedSpaceID"];
			NSString *u = sp[@"uuid"];
			if ([n isKindOfClass:NSNumber.class] && n.unsignedLongLongValue == id && [u isKindOfClass:NSString.class])
				return u;
		}
	}
	return nil;
}

// A store entry's first choice (its Linked side, or Desktop's).
static NSDictionary *firstChoice(NSDictionary *entry) {
	if (![entry isKindOfClass:NSDictionary.class]) return nil;
	NSDictionary *side = entry[@"Linked"];
	if (![side isKindOfClass:NSDictionary.class]) side = entry[@"Desktop"];
	if (![side isKindOfClass:NSDictionary.class]) return nil;
	NSArray *choices = side[@"Content"][@"Choices"];
	if (![choices isKindOfClass:NSArray.class] || choices.count == 0) return nil;
	NSDictionary *c = choices[0];
	return [c isKindOfClass:NSDictionary.class] ? c : nil;
}

// The choice of wallpaper for a display (its UUID) on a space (its UUID):
// the space's own for the display, or for its displays; then the
// display's; then all's.
static NSDictionary *choiceFor(NSString *displayUUID, NSString *spaceUUID) {
	NSString *index = [wallpaperDir() stringByAppendingPathComponent:@"Store/Index.plist"];
	NSDictionary *store = [NSDictionary dictionaryWithContentsOfFile:index];
	if (![store isKindOfClass:NSDictionary.class]) return nil;
	NSDictionary *c = nil;
	NSDictionary *spaces = store[@"Spaces"];
	NSDictionary *space = spaceUUID && [spaces isKindOfClass:NSDictionary.class] ? spaces[spaceUUID] : nil;
	if ([space isKindOfClass:NSDictionary.class]) {
		NSDictionary *displays = space[@"Displays"];
		if (displayUUID && [displays isKindOfClass:NSDictionary.class]) c = firstChoice(displays[displayUUID]);
		if (!c) c = firstChoice(space[@"Default"]);
	}
	NSDictionary *displays = store[@"Displays"];
	if (!c && displayUUID && [displays isKindOfClass:NSDictionary.class]) c = firstChoice(displays[displayUUID]);
	if (!c) c = firstChoice(store[@"AllSpacesAndDisplays"]);
	return c;
}

// An aerial's still, if the choice is an aerial and there is one.
static NSString *aerialStill(NSDictionary *choice) {
	if (![choice[@"Provider"] isEqual:@"com.apple.wallpaper.choice.aerials"]) return nil;
	NSData *conf = choice[@"Configuration"];
	if (![conf isKindOfClass:NSData.class]) return nil;
	NSDictionary *c = [NSPropertyListSerialization propertyListWithData:conf options:0 format:NULL error:NULL];
	NSString *asset = [c isKindOfClass:NSDictionary.class] ? c[@"assetID"] : nil;
	if (![asset isKindOfClass:NSString.class] || [asset containsString:@"/"]) return nil;
	NSString *p = [wallpaperDir() stringByAppendingPathComponent:
	                                  [NSString stringWithFormat:@"aerials/thumbnails/%@.png", asset]];
	return [NSFileManager.defaultManager fileExistsAtPath:p] ? p : nil;
}

// A wallpaper drawn live by a system extension (Sequoia's, say:
// com.apple.wallpaper.choice.X, drawn by com.apple.wallpaper.extension.X)
// has its thumbnail: light or dark, as the desktop is, or its one.
static NSString *extensionStill(NSDictionary *choice, BOOL dark) {
	NSString *prov = choice[@"Provider"];
	NSString *const prefix = @"com.apple.wallpaper.choice.";
	if (![prov isKindOfClass:NSString.class] || ![prov hasPrefix:prefix]) return nil;
	NSString *want = [@"com.apple.wallpaper.extension." stringByAppendingString:[prov substringFromIndex:prefix.length]];
	static NSMutableDictionary *found; // extension ID → its Resources
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		found = [NSMutableDictionary new];
		NSString *dir = @"/System/Library/ExtensionKit/Extensions";
		for (NSString *name in [NSFileManager.defaultManager contentsOfDirectoryAtPath:dir error:NULL]) {
			if (![name hasSuffix:@".appex"]) continue;
			NSString *contents = [[dir stringByAppendingPathComponent:name] stringByAppendingPathComponent:@"Contents"];
			NSDictionary *info = [NSDictionary dictionaryWithContentsOfFile:[contents stringByAppendingPathComponent:@"Info.plist"]];
			NSString *id = info[@"CFBundleIdentifier"];
			if ([id isKindOfClass:NSString.class]) found[id] = [contents stringByAppendingPathComponent:@"Resources"];
		}
	});
	NSString *res;
	@synchronized(found) {
		res = found[want];
	}
	if (!res) return nil;
	for (NSString *name in @[ dark ? @"thumbnail dark.heic" : @"thumbnail light.heic", @"thumbnail.heic" ]) {
		NSString *p = [res stringByAppendingPathComponent:name];
		if ([NSFileManager.defaultManager fileExistsAtPath:p]) return p;
	}
	return nil;
}

// What NSWorkspace says for an aerial.
static NSString *const stockPicture = @"/System/Library/CoreServices/DefaultDesktop.heic";

int zp_mac_wallpaper_path(char *buf, int n) {
	@autoreleasepool {
		NSScreen *screen = NSScreen.mainScreen ?: NSScreen.screens.firstObject;
		if (!screen) return 0;
		NSString *uuid = nil;
		NSNumber *num = screen.deviceDescription[@"NSScreenNumber"];
		if (num) {
			CFUUIDRef u = CGDisplayCreateUUIDFromDisplayID(num.unsignedIntValue);
			if (u) {
				uuid = [(NSString *)CFUUIDCreateString(NULL, u) autorelease];
				CFRelease(u);
			}
		}
		// NSWorkspace's is the space showing's own; only for an aerial
		// does it say the stock picture, and the settings say which.
		NSString *p = [NSWorkspace.sharedWorkspace desktopImageURLForScreen:screen].path;
		if (!p || [p isEqual:stockPicture]) {
			NSDictionary *choice = choiceFor(uuid, spaceShowing(uuid));
			NSString *still = aerialStill(choice) ?: extensionStill(choice, zp_mac_dark());
			if (still) p = still;
		}
		if (!p || ![p getFileSystemRepresentation:buf maxLength:n]) return 0;
		return 1;
	}
}

// appearanceIndex is which of a dynamic wallpaper's images is its light
// or dark one: its metadata's apple_desktop:apr (light and dark), or
// solar's or h24's "ap" (by the sun, or the hour: their light and dark
// ones). Others, or none said: the first.
static size_t appearanceIndex(CGImageSourceRef src, BOOL dark) {
	size_t n = CGImageSourceGetCount(src);
	if (n < 2) return 0;
	CGImageMetadataRef meta = CGImageSourceCopyMetadataAtIndex(src, 0, NULL);
	if (!meta) return 0;
	__block NSDictionary *ap = nil;
	CGImageMetadataEnumerateTagsUsingBlock(meta, NULL, NULL, ^bool(CFStringRef path, CGImageMetadataTagRef tag) {
		NSString *prefix = [(NSString *)CGImageMetadataTagCopyPrefix(tag) autorelease];
		NSString *name = [(NSString *)CGImageMetadataTagCopyName(tag) autorelease];
		if (![prefix isEqual:@"apple_desktop"]) return true;
		if (![name isEqual:@"apr"] && ![name isEqual:@"solar"] && ![name isEqual:@"h24"]) return true;
		id v = [(id)CGImageMetadataTagCopyValue(tag) autorelease];
		if (![v isKindOfClass:NSString.class]) return true;
		NSData *data = [[[NSData alloc] initWithBase64EncodedString:v options:NSDataBase64DecodingIgnoreUnknownCharacters]
		    autorelease];
		NSDictionary *pl = data ? [NSPropertyListSerialization propertyListWithData:data options:0 format:NULL error:NULL] : nil;
		if (![pl isKindOfClass:NSDictionary.class]) return true;
		NSDictionary *d = [name isEqual:@"apr"] ? pl : pl[@"ap"];
		if ([d isKindOfClass:NSDictionary.class]) {
			ap = [d retain];
			return false;
		}
		return true;
	});
	CFRelease(meta);
	NSNumber *i = [ap autorelease][dark ? @"d" : @"l"];
	return [i isKindOfClass:NSNumber.class] && i.unsignedIntegerValue < n ? i.unsignedIntegerValue : 0;
}

unsigned char *zp_mac_image_rgba(const char *path, int maxpx, int dark, int *w, int *h) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
		CGImageSourceRef src = CGImageSourceCreateWithURL((CFURLRef)url, NULL);
		if (!src) return NULL;
		NSDictionary *opts = @{
			(id)kCGImageSourceCreateThumbnailFromImageAlways: @YES,
			(id)kCGImageSourceThumbnailMaxPixelSize: @(maxpx),
			(id)kCGImageSourceCreateThumbnailWithTransform: @YES,
		};
		CGImageRef img = CGImageSourceCreateThumbnailAtIndex(src, appearanceIndex(src, dark), (CFDictionaryRef)opts);
		CFRelease(src);
		if (!img) return NULL;
		size_t iw = CGImageGetWidth(img), ih = CGImageGetHeight(img);
		unsigned char *px = calloc(iw * ih, 4);
		CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
		CGContextRef ctx = px ? CGBitmapContextCreate(px, iw, ih, 8, iw * 4, cs, (CGBitmapInfo)kCGImageAlphaPremultipliedLast) : NULL;
		CGColorSpaceRelease(cs);
		if (!ctx) {
			free(px);
			CGImageRelease(img);
			return NULL;
		}
		CGContextDrawImage(ctx, CGRectMake(0, 0, iw, ih), img);
		CGContextRelease(ctx);
		CGImageRelease(img);
		*w = (int)iw, *h = (int)ih;
		return px;
	}
}

static void poked(CFNotificationCenterRef c, void *observer, CFNotificationName name, const void *object,
                  CFDictionaryRef info) {
	zpMacWallpaperPoke();
}

void zp_mac_wallpaper_watch(void) {
	@autoreleasepool {
		CFNotificationCenterAddObserver(CFNotificationCenterGetDistributedCenter(), (const void *)poked, poked,
		                                CFSTR("AppleInterfaceThemeChangedNotification"), NULL,
		                                CFNotificationSuspensionBehaviorDeliverImmediately);
		// Now, and again a moment later: on a switch of space the new
		// wallpaper isn't always set yet (an unchanged one is dropped by
		// the path and time it's known by).
		void (^poke)(NSNotification *) = ^(NSNotification *n) {
			zpMacWallpaperPoke();
			dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 250 * NSEC_PER_MSEC),
			               dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
				zpMacWallpaperPoke();
			});
		};
		[[NSWorkspace.sharedWorkspace.notificationCenter addObserverForName:NSWorkspaceActiveSpaceDidChangeNotification
		                                                             object:nil
		                                                              queue:nil
		                                                         usingBlock:poke] retain];
		[[NSNotificationCenter.defaultCenter addObserverForName:NSApplicationDidChangeScreenParametersNotification
		                                                 object:nil
		                                                  queue:nil
		                                             usingBlock:poke] retain];
		// The key window moving to another screen (a wallpaper of its own).
		[[NSNotificationCenter.defaultCenter addObserverForName:NSWindowDidChangeScreenNotification
		                                                 object:nil
		                                                  queue:nil
		                                             usingBlock:poke] retain];
	}
}
