### Fixed

- Resizing a transparent image no longer exposes hidden RGB as visible blocks when JPEG would be smaller; keep the resized candidate as PNG when the input has hidden transparent colors. <!-- fix: d5b58506db2478f6be66f9b0a80e207aba673429 --> <!-- cause: JPEG output discarded alpha while the size-based candidate chooser selected it for pixels whose non-zero RGB values were fully transparent --> <!-- tests: TestResizeImageKeepsTransparencyWhenJPEGIsSmaller -->
