// The Mac's file choosers, NSOpenPanel and NSSavePanel: there's no file
// chooser portal.
#import <AppKit/AppKit.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include <stdlib.h>
#include "files_darwin.h"

static NSMutableDictionary *panels; // the open ones, by request (main thread only)

static NSString *str(const char *s) { return s && *s ? [NSString stringWithUTF8String:s] : nil; }

static void chosen(uintptr_t id, NSInteger r, NSSavePanel *p, int save) {
	[panels removeObjectForKey:@(id)];
	if (r != NSModalResponseOK) {
		zpMacChosen(id, -1, NULL);
		return;
	}
	NSArray<NSURL *> *urls = save ? (p.URL ? @[ p.URL ] : @[]) : ((NSOpenPanel *)p).URLs;
	int n = (int)urls.count;
	char **paths = calloc(n ? n : 1, sizeof(char *));
	for (int i = 0; i < n; i++) {
		paths[i] = strdup(urls[i].fileSystemRepresentation);
	}
	zpMacChosen(id, n, paths);
	for (int i = 0; i < n; i++) {
		free(paths[i]);
	}
	free(paths);
}

void zp_mac_choose(uintptr_t id, int save, const char *title, const char *accept, int multiple, int directory,
                   const char *folder, const char *name, const char *exts) {
	@autoreleasepool {
		NSString *t = str(title), *a = str(accept), *f = str(folder), *nm = str(name), *x = str(exts);
		dispatch_async(dispatch_get_main_queue(), ^{
			if (!panels) {
				panels = [[NSMutableDictionary alloc] init];
			}
			NSSavePanel *p;
			if (save) {
				p = [NSSavePanel savePanel];
				if (nm) p.nameFieldStringValue = nm;
			} else {
				NSOpenPanel *o = [NSOpenPanel openPanel];
				o.allowsMultipleSelection = multiple;
				o.canChooseDirectories = directory;
				o.canChooseFiles = !directory;
				p = o;
			}
			p.canCreateDirectories = save || directory;
			if (t) {
				p.title = t;
				p.message = t;
			}
			if (a) p.prompt = a;
			if (f) p.directoryURL = [NSURL fileURLWithPath:f isDirectory:YES];
			if (x && !directory) {
				NSMutableArray *types = [NSMutableArray array];
				for (NSString *e in [x componentsSeparatedByString:@"\n"]) {
					UTType *u = [UTType typeWithFilenameExtension:e];
					if (u) [types addObject:u];
				}
				if (types.count) p.allowedContentTypes = types;
			}
			panels[@(id)] = p;
			[NSApp activateIgnoringOtherApps:YES];
			void (^done)(NSModalResponse) = ^(NSModalResponse r) {
				chosen(id, r, p, save);
			};
			NSWindow *w = NSApp.keyWindow ?: NSApp.mainWindow;
			if (w && !w.attachedSheet) {
				[p beginSheetModalForWindow:w completionHandler:done];
			} else {
				[p beginWithCompletionHandler:done];
			}
		});
	}
}

void zp_mac_choose_cancel(uintptr_t id) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSSavePanel *p = panels[@(id)];
		if (p) [p cancel:nil];
	});
}
