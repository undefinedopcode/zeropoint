#include <stdint.h>

// zp_mac_choose shows an open panel (save 0) or a save panel, as a sheet
// on the key window if there is one, from the main thread; its choice
// comes to zpMacChosen(id, n, paths), n -1 if it was cancelled. exts are
// the file extensions it may choose, newline-separated; empty: any file.
void zp_mac_choose(uintptr_t id, int save, const char *title, const char *accept, int multiple, int directory,
                   const char *folder, const char *name, const char *exts);
// zp_mac_choose_cancel closes request id's panel, if it's still open.
void zp_mac_choose_cancel(uintptr_t id);
void zpMacChosen(uintptr_t id, int n, char **paths);
