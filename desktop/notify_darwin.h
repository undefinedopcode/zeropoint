#include <stdint.h>

int zp_mac_notify_ok(void);
void zp_mac_notify(uint32_t id, const char *title, const char *body, int n, const char **ids, const char **labels,
                   int urgency);
void zp_mac_notify_close(uint32_t id);
void zp_mac_notify_watch(void);
