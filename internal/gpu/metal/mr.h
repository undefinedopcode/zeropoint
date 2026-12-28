// mr.h: zeropoint's Metal renderer's GPU side (mr.m), driven by metal.go
// as the GL one's gp_ functions are by gles.go: one frame at a time,
// encoded into a command buffer for a CAMetalLayer's drawable.
//
// Textures are void * (an id<MTLTexture>, retained): render targets are
// BGRA, images and the glyph atlas RGBA. All of them are top-down.
#ifndef ZEROPOINT_MR_H
#define ZEROPOINT_MR_H

enum {
	MR_QUAD,
	MR_SHADOW,
	MR_GLYPH, // MR_GLYPH + 1 + c: the pass for channel c (0-2 R, G, B; 3 alpha)
	MR_GLYPH_R,
	MR_GLYPH_G,
	MR_GLYPH_B,
	MR_GLYPH_A,
	MR_IMAGE, // blended normally
	MR_IMAGE_MASK, // multiplying what's there by its alpha
	MR_IMAGE_PUNCH, MR_IMAGE_PLUS, // clearing what's there by its alpha
	MR_BLUR,
	MR_COPY,
	MR_N
};

typedef struct mr mr;

// mr_new compiles the shaders (src, Metal's language) for the system's
// default device; NULL, with err, if it can't.
mr *mr_new(const char *src, char *err, int errlen);
// mr_begin waits for the last frame's GPU work, then starts one into
// layer's next drawable (w x h), cleared; 0 if there's none to be had.
int mr_begin(mr *r, void *layer, int w, int h);
// mr_upload puts the frame's instances (quads, shadows, glyphs) where
// mr_draw reads them.
void mr_upload(mr *r, const void *data, long bytes);
void mr_set_atlas(mr *r, void *tex);

void *mr_target(mr *r, int w, int h);
void *mr_texture(mr *r, int w, int h, int mipmaps);
// mr_replace uploads the rectangle x, y, w, h of a stride-pixels-wide
// RGBA image into tex, at the same place.
void mr_replace(void *tex, int stride, const unsigned char *pix, int x, int y, int w, int h);
void mr_mipmaps(mr *r, void *tex);
void mr_release(void *tex);

// mr_bind draws into tex (NULL: the window) through a w x h viewport at
// its top left; clear empties it.
void mr_bind(mr *r, void *tex, int w, int h, int clear);
// mr_draw draws count instances of pipeline pipe from offset bytes into
// the uploaded instances, for a w x h target whose top left is ox, oy.
void mr_draw(mr *r, int pipe, int w, int h, float ox, float oy, long offset, int count);
// mr_image draws one image instance (20 floats: rect, radii, clip,
// params, src) from tex (tw x th), its used region from (tox, toy).
// blend, if not 0, is how its colours mix with back's, a copy of what's
// in the target from (bx, by). colors, if not NULL, is a color matrix, four
// rows of five.
void mr_image(mr *r, int pipe, void *tex, int tw, int th, float tox, float toy, float sat, float bright, int rx, int ry,
              const float *xf, const float *inst, int w, int h, float ox, float oy, int blend, void *back, int bx, int by, const float *colors);
// mr_copy copies sx, sy, sw, sh of src (NULL: the window) to the top
// left dw x dh of dst, filtered when it's scaled.
void mr_copy(mr *r, void *src, int sx, int sy, int sw, int sh, void *dst, int dw, int dh);
// mr_copy_at copies the w x h pixels at (sx, sy) of src (NULL: the
// window) to (dx, dy) of dst.
void mr_copy_at(mr *r, void *src, int sx, int sy, void *dst, int dx, int dy, int w, int h);
// mr_blur runs one Gaussian pass from src into dst over the top left
// w x h, replacing what's there.
void mr_blur(mr *r, void *src, void *dst, int w, int h, int dx, int dy, float sigma, int mirror);

// mr_read reads x, y, w, h of the window as RGBA rows, top first (the
// frame so far is finished first).
void mr_read(mr *r, int x, int y, int w, int h, unsigned char *out);
// mr_read_target is mr_read of the top left w x h of tex, a target.
void mr_read_target(mr *r, void *tex, int w, int h, unsigned char *out);
void mr_finish(mr *r);
void mr_present(mr *r);

// mr_layer is a CAMetalLayer on no view (for tests), retained.
void *mr_layer(void);

#endif
