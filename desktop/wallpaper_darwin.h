// zp_mac_wallpaper_path writes the path of the main screen's wallpaper
// (the screen with the key window) into buf: an aerial's still, else
// the image NSWorkspace has. 0 if there's none.
int zp_mac_wallpaper_path(char *buf, int n);
// zp_mac_image_rgba decodes an image (any ImageIO reads: HEIC too), at
// most maxpx a side, as sRGB RGBA bytes (premultiplied), malloc'd: free
// them. NULL if it can't.
unsigned char *zp_mac_image_rgba(const char *path, int maxpx, int dark, int *w, int *h);
// zp_mac_wallpaper_watch has zpMacWallpaperPoke called (from the main
// thread's run loop) when the wallpaper may have changed: a space
// switched to, screens changed, light or dark.
void zp_mac_wallpaper_watch(void);
void zpMacWallpaperPoke(void);
