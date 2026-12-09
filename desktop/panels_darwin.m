// The Mac's color and font panels, NSColorPanel and NSFontPanel: shared,
// one app-wide each, so the request last shown is the one told of picks.
#import <AppKit/AppKit.h>
#include <string.h>
#include "panels_darwin.h"

@interface ZPPanelTarget : NSObject {
@public
	uintptr_t id;
	NSFont *font; // the font panel's: what its picks convert
}
@end

@implementation ZPPanelTarget
- (void)colorPicked:(NSColorPanel *)p {
	NSColor *c = [p.color colorUsingColorSpace:NSColorSpace.sRGBColorSpace];
	if (c && id) zpMacColorPicked(id, c.redComponent, c.greenComponent, c.blueComponent, c.alphaComponent);
}
// (NSFontManager sends its target changeFont:, NSFontChanging's.)
- (void)changeFont:(NSFontManager *)fm {
	NSFont *f = [fm convertFont:font ?: [NSFont systemFontOfSize:13]];
	if (!f || !id) return;
	[font release];
	font = [f retain];
	int bold = ([fm traitsOfFont:f] & NSBoldFontMask) != 0;
	zpMacFontPicked(id, (char *)f.familyName.UTF8String, f.pointSize, bold);
}
- (NSFontPanelModeMask)validModesForFontPanel:(NSFontPanel *)p {
	return NSFontPanelModeMaskFace | NSFontPanelModeMaskSize | NSFontPanelModeMaskCollection;
}
- (void)dealloc {
	[font release];
	[super dealloc];
}
@end

static ZPPanelTarget *target; // the panels' (main thread only)

static ZPPanelTarget *newTarget(uintptr_t id) {
	if (target) target->id = 0; // (the one before hears no more)
	// (Neither panel keeps its target: neither may point at one released.)
	if (NSColorPanel.sharedColorPanelExists) NSColorPanel.sharedColorPanel.target = nil;
	NSFontManager.sharedFontManager.target = nil;
	[target release];
	target = [[ZPPanelTarget alloc] init];
	target->id = id;
	return target;
}

void zp_mac_color_panel(uintptr_t id, double r, double g, double b, double a, int alpha) {
	dispatch_async(dispatch_get_main_queue(), ^{
		@autoreleasepool {
			ZPPanelTarget *t = newTarget(id);
			NSColorPanel *p = NSColorPanel.sharedColorPanel;
			p.target = nil; // (setting the color mustn't tell anyone)
			p.showsAlpha = alpha != 0;
			p.continuous = YES;
			p.color = [NSColor colorWithSRGBRed:r green:g blue:b alpha:a];
			p.target = t;
			p.action = @selector(colorPicked:);
			[p orderFront:nil];
		}
	});
}

void zp_mac_font_panel(uintptr_t id, const char *family, double points, int bold) {
	NSString *fam = family && *family ? [NSString stringWithUTF8String:family] : nil;
	[fam retain];
	dispatch_async(dispatch_get_main_queue(), ^{
		@autoreleasepool {
			ZPPanelTarget *t = newTarget(id);
			CGFloat size = points > 0 ? points : NSFont.systemFontSize;
			NSFont *f = fam ? [NSFont fontWithName:fam size:size] : nil;
			if (!f && fam) { // (a family's name, not a face's)
				f = [NSFontManager.sharedFontManager fontWithFamily:fam traits:0 weight:5 size:size];
			}
			if (!f) f = [NSFont systemFontOfSize:size];
			if (bold) f = [NSFontManager.sharedFontManager convertFont:f toHaveTrait:NSBoldFontMask];
			t->font = [f retain];
			NSFontManager *fm = NSFontManager.sharedFontManager;
			fm.target = t;
			[fm setSelectedFont:f isMultiple:NO];
			[fm orderFrontFontPanel:nil];
			[fam release];
		}
	});
}

void zp_mac_panel_stop(uintptr_t id) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (!target || target->id != id) return;
		target->id = 0;
		if (!target->font && NSColorPanel.sharedColorPanelExists) { // (a color panel's)
			NSColorPanel.sharedColorPanel.target = nil;
			[NSColorPanel.sharedColorPanel orderOut:nil];
		}
		NSFontManager *fm = NSFontManager.sharedFontManager;
		if (target->font) { // (a font panel's: its manager's target can't be read)
			fm.target = nil;
			[[fm fontPanel:NO] orderOut:nil];
		}
	});
}
