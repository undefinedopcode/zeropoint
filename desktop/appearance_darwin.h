#define ZP_MAC_ACCENT_NONE (-100) // no accent chosen: "multicolour" (blue)

int zp_mac_dark(void);
int zp_mac_accent(void); // AppleAccentColor: -1 graphite, 0 red ... 6 pink
int zp_mac_contrast(void);
int zp_mac_reduce_motion(void);
// zp_mac_watch has zpMacAppearanceChanged called as any of them changes,
// from the main thread's run loop: an app's event loop.
void zp_mac_watch(void);
void zpMacAppearanceChanged(void);
