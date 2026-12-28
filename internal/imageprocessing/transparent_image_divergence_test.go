// SPDX-License-Identifier: MIT

package imageprocessing

// allowsTransparentJPEGProtectionDivergence is the explicit parity allowance for D663:
// Pi chooses JPEG for a resized PNG with hidden RGB under fully transparent pixels,
// while PiG intentionally keeps PNG so the hidden colors cannot become visible.
func allowsTransparentJPEGProtectionDivergence(c processImageCase, raw []byte, got, want processImageOutcome) bool {
	if !c.AutoResize || got.MimeType != "image/png" || want.MimeType != "image/jpeg" {
		return false
	}
	src, err := decodeAutoOriented(raw)
	return err == nil && shouldPreserveTransparentPixels(raw) && imageHasHiddenTransparentColors(src)
}
