# libjxl, as WebAssembly

decode.wasm.gz is libjxl v0.11.2 (BSD: LICENSE.libjxl) with decode.c,
built by Makefile. All of it is as it is in github.com/gen2brain/jpegxl
v0.6.0 (lib/; MIT: LICENSE), whose build it is, not ours:

    sha256 f56b04c430c3987ff33637c8c1868a1664a1cd538ff7dd9d0455787acc87b071

It imports only WASI's fd_write and fd_close (for its own messages, which
are dropped). decode.c writes how long each frame is to delay in
config_only too, so there must be room for them all.
