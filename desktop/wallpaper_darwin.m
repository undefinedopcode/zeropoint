// The Mac's wallpaper, for its color. NSWorkspace says which image it
// is (the space showing's), but for an aerial (a video) it says the stock DefaultDesktop.heic;
// the wallpaper's settings say which aerial, and it keeps a still of
// each. (Those aren't documented: where they can't be read, NSWorkspace's
// answer stands.) No screen's captured: that would need permission.
#import <AppKit/AppKit.h>
#import <ImageIO/ImageIO.h>
#include "wallpaper_darwin.h"

static NSString *wallpaperDir(void) {
	return [NSHomeDirectory() stringByAppendingPathComponent:@"Library/Application Support/com.apple.wallpaper"];
}

// The choice of wallpaper for a display (its UUID), or for them all.
static NSDictionary *choiceFor(NSString *displayUUID) {
	NSString *index = [wallpaperDir() stringByAppendingPathComponent:@"Store/Index.plist"];
	NSDictionary *store = [NSDictionary dictionaryWithContentsOfFile:index];
	if (![store isKindOfClass:NSDictionary.class]) return nil;
	// TODO: a space's own aerial (store[@"Spaces"]): which space is
	// showing isn't public. (A space's own picture is NSWorkspace's.)
	NSDictionary *entry = nil;
	NSDictionary *displays = store[@"Displays"];
	if (displayUUID && [displays isKindOfClass:NSDictionary.class]) entry = displays[displayUUID];
	if (![entry isKindOfClass:NSDictionary.class]) entry = store[@"AllSpacesAndDisplays"];
	if (![entry isKindOfClass:NSDictionary.class]) return nil;
	NSDictionary *side = entry[@"Linked"];
	if (![side isKindOfClass:NSDictionary.class]) side = entry[@"Desktop"];
	if (![side isKindOfClass:NSDictionary.class]) return nil;
	NSArray *choices = side[@"Content"][@"Choices"];
	if (![choices isKindOfClass:NSArray.class] || choices.count == 0) return nil;
	NSDictionary *c = choices[0];
	return [c isKindOfClass:NSDictionary.class] ? c : nil;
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
			NSString *still = aerialStill(choiceFor(uuid));
			if (still) p = still;
		}
		if (!p || ![p getFileSystemRepresentation:buf maxLength:n]) return 0;
		return 1;
	}
}

unsigned char *zp_mac_image_rgba(const char *path, int maxpx, int *w, int *h) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
		CGImageSourceRef src = CGImageSourceCreateWithURL((CFURLRef)url, NULL);
		if (!src) return NULL;
		// TODO: a dynamic wallpaper's (several images) light or dark one,
		// as the appearance is; its first, for now.
		NSDictionary *opts = @{
			(id)kCGImageSourceCreateThumbnailFromImageAlways: @YES,
			(id)kCGImageSourceThumbnailMaxPixelSize: @(maxpx),
			(id)kCGImageSourceCreateThumbnailWithTransform: @YES,
		};
		CGImageRef img = CGImageSourceCreateThumbnailAtIndex(src, 0, (CFDictionaryRef)opts);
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
