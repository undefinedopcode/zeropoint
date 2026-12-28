// mr.m: the Metal renderer's GPU side (see mr.h). Manual retain and
// release, as the Cocoa backend's shim.
#import <Metal/Metal.h>
#import <QuartzCore/CAMetalLayer.h>
#include <string.h>
#include "mr.h"

struct mr {
	id<MTLDevice> dev;
	id<MTLCommandQueue> q;
	id<MTLRenderPipelineState> p[MR_N];
	id<MTLBuffer> inst;
	CAMetalLayer *layer;
	id<CAMetalDrawable> drawable;
	id<MTLCommandBuffer> cmd;  // the frame's, being encoded
	id<MTLCommandBuffer> last; // the last frame's, committed
	id<MTLRenderCommandEncoder> enc;
	id<MTLTexture> target; // drawn into (nil: the window)
	int tw, th, clear;
	id<MTLTexture> atlas;
};

// Blending: 0 none, 1 normal (premultiplied over), 2 mask, 3 punch, 4 plus.
static id<MTLRenderPipelineState> pipeline(mr *r, id<MTLLibrary> lib, NSString *vs, NSString *fs, int blend,
                                           MTLColorWriteMask mask, char *err, int errlen) {
	MTLRenderPipelineDescriptor *d = [[MTLRenderPipelineDescriptor new] autorelease];
	d.vertexFunction = [[lib newFunctionWithName:vs] autorelease];
	d.fragmentFunction = [[lib newFunctionWithName:fs] autorelease];
	MTLRenderPipelineColorAttachmentDescriptor *c = d.colorAttachments[0];
	c.pixelFormat = MTLPixelFormatBGRA8Unorm;
	c.writeMask = mask;
	if (blend) {
		MTLBlendFactor src = MTLBlendFactorOne, dst = MTLBlendFactorOneMinusSourceAlpha;
		if (blend == 2) src = MTLBlendFactorZero, dst = MTLBlendFactorSourceAlpha;
		if (blend == 3) src = MTLBlendFactorZero, dst = MTLBlendFactorOneMinusSourceAlpha;
		if (blend == 4) dst = MTLBlendFactorOne;
		c.blendingEnabled = YES;
		c.sourceRGBBlendFactor = c.sourceAlphaBlendFactor = src;
		c.destinationRGBBlendFactor = c.destinationAlphaBlendFactor = dst;
	}
	NSError *e = nil;
	id<MTLRenderPipelineState> p = [r->dev newRenderPipelineStateWithDescriptor:d error:&e];
	if (!p) snprintf(err, errlen, "metal: pipeline %s: %s", fs.UTF8String, e.localizedDescription.UTF8String);
	return p;
}

mr *mr_new(const char *src, char *err, int errlen) {
	@autoreleasepool {
		id<MTLDevice> dev = MTLCreateSystemDefaultDevice();
		if (!dev) {
			snprintf(err, errlen, "metal: no device");
			return NULL;
		}
		NSError *e = nil;
		id<MTLLibrary> lib = [[dev newLibraryWithSource:@(src) options:nil error:&e] autorelease];
		if (!lib) {
			snprintf(err, errlen, "metal: shaders: %s", e.localizedDescription.UTF8String);
			[dev release];
			return NULL;
		}
		mr *r = calloc(1, sizeof *r);
		r->dev = dev;
		r->q = [dev newCommandQueue];
		struct {
			int i;
			NSString *vs, *fs;
			int blend;
			MTLColorWriteMask mask;
		} ps[] = {
		    {MR_QUAD, @"quad_vs", @"quad_fs", 1, MTLColorWriteMaskAll},
		    {MR_SHADOW, @"shadow_vs", @"shadow_fs", 1, MTLColorWriteMaskAll},
		    {MR_GLYPH, @"glyph_vs", @"glyph_fs", 1, MTLColorWriteMaskAll},
		    {MR_GLYPH_R, @"glyph_vs", @"glyph_fs", 1, MTLColorWriteMaskRed},
		    {MR_GLYPH_G, @"glyph_vs", @"glyph_fs", 1, MTLColorWriteMaskGreen},
		    {MR_GLYPH_B, @"glyph_vs", @"glyph_fs", 1, MTLColorWriteMaskBlue},
		    {MR_GLYPH_A, @"glyph_vs", @"glyph_fs", 1, MTLColorWriteMaskAlpha},
		    {MR_IMAGE, @"image_vs", @"image_fs", 1, MTLColorWriteMaskAll},
		    {MR_IMAGE_MASK, @"image_vs", @"image_fs", 2, MTLColorWriteMaskAll},
		    {MR_IMAGE_PUNCH, @"image_vs", @"image_fs", 3, MTLColorWriteMaskAll},
		    {MR_IMAGE_PLUS, @"image_vs", @"image_fs", 4, MTLColorWriteMaskAll},
		    {MR_BLUR, @"full_vs", @"blur_fs", 0, MTLColorWriteMaskAll},
		    {MR_COPY, @"full_vs", @"copy_fs", 0, MTLColorWriteMaskAll},
		};
		for (size_t i = 0; i < sizeof ps / sizeof ps[0]; i++) {
			r->p[ps[i].i] = pipeline(r, lib, ps[i].vs, ps[i].fs, ps[i].blend, ps[i].mask, err, errlen);
			if (!r->p[ps[i].i]) {
				for (int j = 0; j < MR_N; j++) [r->p[j] release];
				[r->q release];
				[dev release];
				free(r);
				return NULL;
			}
		}
		return r;
	}
}

static void end_enc(mr *r) {
	if (r->enc) {
		[r->enc endEncoding];
		[r->enc release];
		r->enc = nil;
	}
}

static id<MTLTexture> cur_tex(mr *r) { return r->target ? r->target : r->drawable.texture; }

// enc is the encoder drawing into the bound target, begun if it isn't.
static id<MTLRenderCommandEncoder> enc(mr *r) {
	if (r->enc) return r->enc;
	MTLRenderPassDescriptor *d = [MTLRenderPassDescriptor renderPassDescriptor];
	d.colorAttachments[0].texture = cur_tex(r);
	d.colorAttachments[0].loadAction = r->clear ? MTLLoadActionClear : MTLLoadActionLoad;
	d.colorAttachments[0].clearColor = MTLClearColorMake(0, 0, 0, 0);
	d.colorAttachments[0].storeAction = MTLStoreActionStore;
	r->clear = 0;
	r->enc = [[r->cmd renderCommandEncoderWithDescriptor:d] retain];
	[r->enc setViewport:(MTLViewport){0, 0, r->tw, r->th, 0, 1}];
	return r->enc;
}

// renew commits the frame so far and waits for it, going on in a new
// command buffer.
static void renew(mr *r) {
	end_enc(r);
	[r->cmd commit];
	[r->cmd waitUntilCompleted];
	[r->cmd release];
	r->cmd = [[r->q commandBuffer] retain];
}

int mr_begin(mr *r, void *layer, int w, int h) {
	@autoreleasepool {
		if (r->cmd) { // a frame not presented
			end_enc(r);
			[r->cmd commit];
			[r->last release];
			r->last = r->cmd;
			r->cmd = nil;
			[r->drawable release];
			r->drawable = nil;
		}
		// One frame at a time: what it uploads can't change under the
		// GPU's last.
		if (r->last) {
			[r->last waitUntilCompleted];
			[r->last release];
			r->last = nil;
		}
		CAMetalLayer *l = (CAMetalLayer *)layer;
		if (!l || w <= 0 || h <= 0) return 0;
		if (l.device != r->dev) l.device = r->dev;
		if (l.pixelFormat != MTLPixelFormatBGRA8Unorm) l.pixelFormat = MTLPixelFormatBGRA8Unorm;
		if (l.framebufferOnly) l.framebufferOnly = NO; // backdrops and captures read it
		if (!CGSizeEqualToSize(l.drawableSize, CGSizeMake(w, h))) l.drawableSize = CGSizeMake(w, h);
		r->layer = l;
		r->drawable = [[l nextDrawable] retain];
		if (!r->drawable) return 0;
		r->cmd = [[r->q commandBuffer] retain];
		r->target = nil;
		r->tw = w, r->th = h, r->clear = 1;
		enc(r);
		return 1;
	}
}

void mr_upload(mr *r, const void *data, long bytes) {
	if (bytes <= 0) return;
	if (!r->inst || r->inst.length < (NSUInteger)bytes) {
		[r->inst release];
		NSUInteger n = 64 * 1024;
		while (n < (NSUInteger)bytes) n *= 2;
		r->inst = [r->dev newBufferWithLength:n options:MTLResourceStorageModeShared | MTLResourceCPUCacheModeWriteCombined];
	}
	memcpy(r->inst.contents, data, bytes);
}

void mr_set_atlas(mr *r, void *tex) { r->atlas = (id<MTLTexture>)tex; }

void *mr_target(mr *r, int w, int h) {
	@autoreleasepool {
		MTLTextureDescriptor *d = [MTLTextureDescriptor texture2DDescriptorWithPixelFormat:MTLPixelFormatBGRA8Unorm
		                                                                             width:w
		                                                                            height:h
		                                                                         mipmapped:NO];
		d.usage = MTLTextureUsageRenderTarget | MTLTextureUsageShaderRead;
		d.storageMode = MTLStorageModePrivate;
		return [r->dev newTextureWithDescriptor:d];
	}
}

void *mr_texture(mr *r, int w, int h, int mipmaps) {
	@autoreleasepool {
		MTLTextureDescriptor *d = [MTLTextureDescriptor texture2DDescriptorWithPixelFormat:MTLPixelFormatRGBA8Unorm
		                                                                             width:w
		                                                                            height:h
		                                                                         mipmapped:mipmaps != 0];
		d.usage = MTLTextureUsageShaderRead;
		return [r->dev newTextureWithDescriptor:d];
	}
}

void mr_replace(void *tex, int stride, const unsigned char *pix, int x, int y, int w, int h) {
	if (w <= 0 || h <= 0) return;
	[(id<MTLTexture>)tex replaceRegion:MTLRegionMake2D(x, y, w, h)
	                       mipmapLevel:0
	                         withBytes:pix + ((size_t)y * stride + x) * 4
	                       bytesPerRow:(NSUInteger)stride * 4];
}

void mr_mipmaps(mr *r, void *tex) {
	@autoreleasepool {
		if (!r->cmd) return;
		end_enc(r);
		id<MTLBlitCommandEncoder> b = [r->cmd blitCommandEncoder];
		[b generateMipmapsForTexture:(id<MTLTexture>)tex];
		[b endEncoding];
	}
}

void mr_release(void *tex) { [(id)tex release]; }

void mr_bind(mr *r, void *tex, int w, int h, int clear) {
	@autoreleasepool {
		id<MTLTexture> t = (id<MTLTexture>)tex;
		if (r->target == t && r->tw == w && r->th == h && !clear) return;
		end_enc(r);
		r->target = t;
		r->tw = w, r->th = h, r->clear = clear;
		if (clear) enc(r);
	}
}

void mr_draw(mr *r, int pipe, int w, int h, float ox, float oy, long offset, int count) {
	@autoreleasepool {
		if (count <= 0 || !r->inst) return;
		id<MTLRenderCommandEncoder> e = enc(r);
		[e setRenderPipelineState:r->p[pipe]];
		[e setVertexBuffer:r->inst offset:offset atIndex:0];
		float u[4] = {w, h, ox, oy};
		[e setVertexBytes:u length:sizeof u atIndex:1];
		if (pipe >= MR_GLYPH && pipe <= MR_GLYPH_A) {
			[e setFragmentTexture:r->atlas atIndex:0];
			int ch = pipe == MR_GLYPH ? -1 : pipe - MR_GLYPH_R;
			[e setFragmentBytes:&ch length:sizeof ch atIndex:0];
		}
		[e drawPrimitives:MTLPrimitiveTypeTriangleStrip vertexStart:0 vertexCount:4 instanceCount:count];
	}
}

void mr_image(mr *r, int pipe, void *tex, int tw, int th, float tox, float toy, float sat, float bright, int rx, int ry,
              const float *xf, const float *inst, int w, int h, float ox, float oy, int blend, void *back, int bx, int by, const float *colors) {
	@autoreleasepool {
		id<MTLRenderCommandEncoder> e = enc(r);
		[e setRenderPipelineState:r->p[pipe]];
		[e setVertexBytes:inst length:20 * sizeof(float) atIndex:0];
		float u[4] = {w, h, ox, oy};
		[e setVertexBytes:u length:sizeof u atIndex:1];
		// Rows (a, c, e), (b, d, f), (g, h, i).
		float x[12] = {1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0};
		if (xf) {
			x[0] = xf[0], x[1] = xf[2], x[2] = xf[4];
			x[4] = xf[1], x[5] = xf[3], x[6] = xf[5];
			x[8] = xf[6], x[9] = xf[7], x[10] = xf[8];
		}
		[e setVertexBytes:x length:sizeof x atIndex:2];
		float f[32] = {tw, th, tox, toy, sat, bright, rx ? 1 : 0, ry ? 1 : 0, blend, bx, by, colors ? 1 : 0};
		for (int i = 0; colors && i < 4; i++) {
			for (int j = 0; j < 4; j++) f[12 + i * 4 + j] = colors[i * 5 + j];
			f[28 + i] = colors[i * 5 + 4];
		}
		[e setFragmentBytes:f length:sizeof f atIndex:0];
		[e setFragmentTexture:(id<MTLTexture>)tex atIndex:0];
		[e setFragmentTexture:(id<MTLTexture>)(blend ? back : tex) atIndex:1];
		[e drawPrimitives:MTLPrimitiveTypeTriangleStrip vertexStart:0 vertexCount:4 instanceCount:1];
	}
}

// pass draws pipeline pipe once over the top left w x h of dst, reading
// src, with fragment bytes u (n of them); what dst held there is replaced.
static void pass(mr *r, int pipe, id<MTLTexture> src, id<MTLTexture> dst, int w, int h, const void *u, int n) {
	end_enc(r);
	MTLRenderPassDescriptor *d = [MTLRenderPassDescriptor renderPassDescriptor];
	d.colorAttachments[0].texture = dst;
	d.colorAttachments[0].loadAction = MTLLoadActionDontCare;
	d.colorAttachments[0].storeAction = MTLStoreActionStore;
	id<MTLRenderCommandEncoder> e = [r->cmd renderCommandEncoderWithDescriptor:d];
	[e setViewport:(MTLViewport){0, 0, w, h, 0, 1}];
	[e setRenderPipelineState:r->p[pipe]];
	[e setFragmentTexture:src atIndex:0];
	[e setFragmentBytes:u length:n atIndex:0];
	[e drawPrimitives:MTLPrimitiveTypeTriangleStrip vertexStart:0 vertexCount:4];
	[e endEncoding];
}

void mr_copy(mr *r, void *src, int sx, int sy, int sw, int sh, void *dst, int dw, int dh) {
	@autoreleasepool {
		id<MTLTexture> s = src ? (id<MTLTexture>)src : r->drawable.texture;
		float u[8] = {sx, sy, sw, sh, dw, dh, s.width, s.height};
		pass(r, MR_COPY, s, (id<MTLTexture>)dst, dw, dh, u, sizeof u);
	}
}

void mr_copy_at(mr *r, void *src, int sx, int sy, void *dst, int dx, int dy, int w, int h) {
	@autoreleasepool {
		id<MTLTexture> s = src ? (id<MTLTexture>)src : r->drawable.texture;
		end_enc(r);
		id<MTLBlitCommandEncoder> b = [r->cmd blitCommandEncoder];
		[b copyFromTexture:s
		         sourceSlice:0
		         sourceLevel:0
		        sourceOrigin:MTLOriginMake(sx, sy, 0)
		          sourceSize:MTLSizeMake(w, h, 1)
		           toTexture:(id<MTLTexture>)dst
		    destinationSlice:0
		    destinationLevel:0
		   destinationOrigin:MTLOriginMake(dx, dy, 0)];
		[b endEncoding];
	}
}

void mr_blur(mr *r, void *src, void *dst, int w, int h, int dx, int dy, float sigma, int mirror) {
	@autoreleasepool {
		struct {
			int dir[2], max[2];
			float sigma, mirror, pad[2];
		} u = {{dx, dy}, {w - 1, h - 1}, sigma, mirror, {0}};
		pass(r, MR_BLUR, (id<MTLTexture>)src, (id<MTLTexture>)dst, w, h, &u, sizeof u);
	}
}

static void read_tex(mr *r, id<MTLTexture> t, int x, int y, int w, int h, unsigned char *out);

void mr_read(mr *r, int x, int y, int w, int h, unsigned char *out) {
	if (r->drawable) read_tex(r, r->drawable.texture, x, y, w, h, out);
}

void mr_read_target(mr *r, void *tex, int w, int h, unsigned char *out) { read_tex(r, (id<MTLTexture>)tex, 0, 0, w, h, out); }

static void read_tex(mr *r, id<MTLTexture> t, int x, int y, int w, int h, unsigned char *out) {
	@autoreleasepool {
		if (!r->cmd) return;
		if (x < 0 || y < 0 || w <= 0 || h <= 0 || x + w > (int)t.width || y + h > (int)t.height) return;
		end_enc(r);
		NSUInteger row = (NSUInteger)w * 4;
		id<MTLBuffer> buf = [[r->dev newBufferWithLength:row * h options:MTLResourceStorageModeShared] autorelease];
		id<MTLBlitCommandEncoder> b = [r->cmd blitCommandEncoder];
		[b copyFromTexture:t
		         sourceSlice:0
		         sourceLevel:0
		        sourceOrigin:MTLOriginMake(x, y, 0)
		          sourceSize:MTLSizeMake(w, h, 1)
		            toBuffer:buf
		   destinationOffset:0
		destinationBytesPerRow:row
		destinationBytesPerImage:row * h];
		[b endEncoding];
		renew(r);
		// BGRA to RGBA.
		const unsigned char *p = buf.contents;
		for (NSUInteger i = 0; i < row * h; i += 4) {
			out[i] = p[i + 2], out[i + 1] = p[i + 1], out[i + 2] = p[i], out[i + 3] = p[i + 3];
		}
	}
}

void mr_finish(mr *r) {
	@autoreleasepool {
		if (r->cmd) renew(r);
	}
}

void mr_present(mr *r) {
	@autoreleasepool {
		if (!r->cmd) return;
		end_enc(r);
		if (r->layer.presentsWithTransaction) {
			// In step with the window's own changes (a live resize).
			[r->cmd commit];
			[r->cmd waitUntilScheduled];
			[r->drawable present];
		} else {
			[r->cmd presentDrawable:r->drawable];
			[r->cmd commit];
		}
		r->last = r->cmd;
		r->cmd = nil;
		[r->drawable release];
		r->drawable = nil;
	}
}

void *mr_layer(void) {
	@autoreleasepool {
		return [[CAMetalLayer layer] retain];
	}
}
