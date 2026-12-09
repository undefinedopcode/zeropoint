// The Mac's Now Playing, MediaPlayer's: what's playing, and the commands
// the media keys, Control Center and the lock screen send. (The app has
// one: its commands' handlers are added once, the request they're for
// swapped.)
#import <AppKit/AppKit.h>
#import <MediaPlayer/MediaPlayer.h>
#include "nowplaying_darwin.h"

// The MediaCommandKinds (mpris.go's).
enum { kPlay, kPause, kPlayPause, kStop, kNext, kPrevious, kSeek, kSetPosition, kSetLoop, kSetShuffle };

static uintptr_t current; // the player's (main thread only); 0 none
static int started;

static MPRemoteCommandHandlerStatus np_command(int kind, double value) {
	if (!current) return MPRemoteCommandHandlerStatusNoActionableNowPlayingItem;
	zpMacMediaCommand(current, kind, value);
	return MPRemoteCommandHandlerStatusSuccess;
}

static void addHandlers(void) {
	MPRemoteCommandCenter *cc = MPRemoteCommandCenter.sharedCommandCenter;
	struct { MPRemoteCommand *c; int kind; } simple[] = {
		{cc.playCommand, kPlay}, {cc.pauseCommand, kPause}, {cc.togglePlayPauseCommand, kPlayPause},
		{cc.stopCommand, kStop}, {cc.nextTrackCommand, kNext}, {cc.previousTrackCommand, kPrevious},
	};
	for (size_t i = 0; i < sizeof simple / sizeof simple[0]; i++) {
		int kind = simple[i].kind;
		[simple[i].c addTargetWithHandler:^(MPRemoteCommandEvent *e) { return np_command(kind, 0); }];
	}
	[cc.changePlaybackPositionCommand addTargetWithHandler:^(MPRemoteCommandEvent *e) {
		return np_command(kSetPosition, ((MPChangePlaybackPositionCommandEvent *)e).positionTime);
	}];
	[cc.changeRepeatModeCommand addTargetWithHandler:^(MPRemoteCommandEvent *e) {
		MPRepeatType r = ((MPChangeRepeatModeCommandEvent *)e).repeatType;
		return np_command(kSetLoop, r == MPRepeatTypeOne ? 1 : r == MPRepeatTypeAll ? 2 : 0);
	}];
	[cc.changeShuffleModeCommand addTargetWithHandler:^(MPRemoteCommandEvent *e) {
		return np_command(kSetShuffle, ((MPChangeShuffleModeCommandEvent *)e).shuffleType != MPShuffleTypeOff);
	}];
}

void zp_mac_np_start(uintptr_t id) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (!started) {
			started = 1;
			addHandlers();
		}
		current = id;
	});
}

static NSString *str(const char *s) { return s && *s ? [NSString stringWithUTF8String:s] : nil; }

static NSMutableDictionary *info; // what's shown (main thread only)
static NSString *artShown;        // its cover's file
static MPMediaItemArtwork *artwork;

void zp_mac_np_set(int status, const char *title, const char *artist, const char *album, const char *art,
                   double length, double elapsed, int loop, int shuffle, unsigned can) {
	NSString *t = [str(title) retain], *ar = [str(artist) retain], *al = [str(album) retain], *pic = [str(art) retain];
	dispatch_async(dispatch_get_main_queue(), ^{
		@autoreleasepool {
			if (!current) goto done;
			MPNowPlayingInfoCenter *np = MPNowPlayingInfoCenter.defaultCenter;
			MPRemoteCommandCenter *cc = MPRemoteCommandCenter.sharedCommandCenter;
			cc.playCommand.enabled = (can >> kPlay) & 1;
			cc.pauseCommand.enabled = (can >> kPause) & 1;
			cc.togglePlayPauseCommand.enabled = (can >> kPlayPause) & 1;
			cc.stopCommand.enabled = (can >> kStop) & 1;
			cc.nextTrackCommand.enabled = (can >> kNext) & 1;
			cc.previousTrackCommand.enabled = (can >> kPrevious) & 1;
			cc.changePlaybackPositionCommand.enabled = (can >> kSetPosition) & 1;
			cc.changeRepeatModeCommand.currentRepeatType = loop == 1 ? MPRepeatTypeOne : loop == 2 ? MPRepeatTypeAll : MPRepeatTypeOff;
			cc.changeShuffleModeCommand.currentShuffleType = shuffle ? MPShuffleTypeItems : MPShuffleTypeOff;
			if (!t) {
				np.nowPlayingInfo = nil;
				np.playbackState = MPNowPlayingPlaybackStateStopped;
				[info release];
				info = nil;
				goto done;
			}
			if (!info) info = [[NSMutableDictionary alloc] init];
			[info removeAllObjects];
			info[MPMediaItemPropertyTitle] = t;
			if (ar) info[MPMediaItemPropertyArtist] = ar;
			if (al) info[MPMediaItemPropertyAlbumTitle] = al;
			info[MPNowPlayingInfoPropertyMediaType] = @(MPNowPlayingInfoMediaTypeAudio);
			if (length > 0) info[MPMediaItemPropertyPlaybackDuration] = @(length);
			info[MPNowPlayingInfoPropertyElapsedPlaybackTime] = @(elapsed);
			info[MPNowPlayingInfoPropertyPlaybackRate] = @(status == 1 ? 1.0 : 0.0);
			if (!pic || ![pic isEqual:artShown]) {
				[artwork release];
				artwork = nil;
				[artShown release];
				artShown = [pic retain];
				NSImage *img = pic ? [[[NSImage alloc] initWithContentsOfFile:pic] autorelease] : nil;
				if (img) {
					artwork = [[MPMediaItemArtwork alloc] initWithBoundsSize:img.size
					                                          requestHandler:^NSImage *(CGSize s) { return img; }];
				}
			}
			if (artwork) info[MPMediaItemPropertyArtwork] = artwork;
			np.nowPlayingInfo = info;
			np.playbackState = status == 1 ? MPNowPlayingPlaybackStatePlaying
			                   : status == 2 ? MPNowPlayingPlaybackStatePaused
			                                 : MPNowPlayingPlaybackStateStopped;
		}
	done:
		[t release];
		[ar release];
		[al release];
		[pic release];
	});
}

void zp_mac_np_seeked(double elapsed) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (!current || !info) return;
		info[MPNowPlayingInfoPropertyElapsedPlaybackTime] = @(elapsed);
		MPNowPlayingInfoCenter.defaultCenter.nowPlayingInfo = info;
	});
}

void zp_mac_np_stop(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		current = 0;
		MPNowPlayingInfoCenter.defaultCenter.nowPlayingInfo = nil;
		MPNowPlayingInfoCenter.defaultCenter.playbackState = MPNowPlayingPlaybackStateStopped;
	});
}
