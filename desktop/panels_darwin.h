#include <stdint.h>

// zp_mac_color_panel shows the shared NSColorPanel with rgba chosen; it
// calls zpMacColorPicked(id, ...) as the user picks, until
// zp_mac_panel_stop(id) or another panel's shown.
void zp_mac_color_panel(uintptr_t id, double r, double g, double b, double a, int alpha);
// zp_mac_font_panel shows the shared NSFontPanel with the font chosen;
// it calls zpMacFontPicked(id, ...) as the user picks.
void zp_mac_font_panel(uintptr_t id, const char *family, double points, int bold);
void zp_mac_panel_stop(uintptr_t id);

void zpMacColorPicked(uintptr_t id, double r, double g, double b, double a);
void zpMacFontPicked(uintptr_t id, char *family, double points, int bold);
