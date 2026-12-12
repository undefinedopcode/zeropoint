# fontscan, in zeropoint

This is github.com/go-text/typesetting/fontscan at v0.3.5, under the
Unlicense or BSD-3-Clause (LICENSE), with zeropoint's changes below. The
rest of go-text/typesetting is used as a module as usual. To update, copy
a newer fontscan over this one and re-apply what's still needed.

Upstream's tests that need go-text's test fonts (`testutils`, and through
it the typesetting-utils module) are left out, to keep that module out of
zeropoint's go.mod; fontmap_sample_test.go went with them. They pass
upstream on the unchanged code.

## Changes

1. **Font maps share the system index and faces** (zeropoint_shared.go,
   fontmap.go). internal/text keeps a font map for each family list a
   page uses. Each map copied the whole system index into its database
   and script map, and loaded and cached its own face for each font file
   it used, so a fallback font such as a 19 MB CJK collection was parsed
   and held once per map. Now a map that starts from the system fonts
   takes one shared, clipped copy of the index (its own AddFace/AddFont
   appends copy it first), and maps given the same `FaceCache` with
   `ShareFaces` load each file's face once. A FaceCache is not
   synchronised, as the maps aren't: one goroutine at a time.
