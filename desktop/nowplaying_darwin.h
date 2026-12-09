#include <stdint.h>

// The Mac's Now Playing: MPNowPlayingInfoCenter shows what's playing,
// MPRemoteCommandCenter's commands (the media keys, Control Center, the
// lock screen) come to zpMacMediaCommand(id, kind, value).
void zp_mac_np_start(uintptr_t id);
// zp_mac_np_set: status 0 stopped, 1 playing, 2 paused; no title, no
// track. loop 0 none, 1 track, 2 playlist. can: the commands offered, a
// bit a MediaCommandKind.
void zp_mac_np_set(int status, const char *title, const char *artist, const char *album, const char *art,
                   double length, double elapsed, int loop, int shuffle, unsigned can);
void zp_mac_np_seeked(double elapsed);
void zp_mac_np_stop(void);

void zpMacMediaCommand(uintptr_t id, int kind, double value);
