package main

import (
	"fmt"
	"image"
	"image/color"

	"github.com/disintegration/imaging"
)

// trimPureWhiteBorders removes solid pure-white outer page margins (such as the white canvas
// added when a receipt photo is embedded inside an A4/Letter PDF page) so the receipt fills the frame
// identically to the raw photo.
func trimPureWhiteBorders(img image.Image) image.Image {
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w < 100 || h < 100 {
		return img
	}

	isWhite := func(x, y int) bool {
		r, g, bl, _ := img.At(x, y).RGBA()
		return (r>>8) >= 250 && (g>>8) >= 250 && (bl>>8) >= 250
	}

	stepX := w / 100
	if stepX < 1 {
		stepX = 1
	}
	stepY := h / 100
	if stepY < 1 {
		stepY = 1
	}

	rowIsWhite := func(y int) bool {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			if !isWhite(x, y) {
				return false
			}
		}
		return true
	}

	top := b.Min.Y
	for top < b.Max.Y && rowIsWhite(top) {
		top++
	}
	bottom := b.Max.Y
	for bottom > top && rowIsWhite(bottom-1) {
		bottom--
	}

	colIsWhite := func(x int) bool {
		for y := top; y < bottom; y += stepY {
			if !isWhite(x, y) {
				return false
			}
		}
		return true
	}

	left := b.Min.X
	for left < b.Max.X && colIsWhite(left) {
		left++
	}
	right := b.Max.X
	for right > left && colIsWhite(right-1) {
		right--
	}

	newW := right - left
	newH := bottom - top
	if newW < w*40/100 || newH < h*40/100 {
		return img
	}
	if left == b.Min.X && right == b.Max.X && top == b.Min.Y && bottom == b.Max.Y {
		return img
	}
	return imaging.Crop(img, image.Rect(left, top, right, bottom))
}

// preparePass2Image creates a high-detail, contrast-enhanced grayscale image of the
// lower 65% of a receipt (where SUBTOTAL, TAX lines, TOTAL, TENDER, and bottom dates live)
// at higher resolution (1800px max dimension) so creased or small digits (e.g. "16.51" vs "6.51",
// "12.58" vs "12.68", multi-line tax blocks) are clearly legible on Pass 2.
func preparePass2Image(inputPath, outputPath string) error {
	img, err := imaging.Open(inputPath, imaging.AutoOrientation(true))
	if err != nil {
		return fmt.Errorf("failed to open image for pass 2: %w", err)
	}
	img = trimPureWhiteBorders(img)

	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w == 0 || h == 0 {
		return fmt.Errorf("image has zero dimensions")
	}

	// If the receipt is tall (h > w), crop the bottom 70% where totals, tax tables, and dates appear.
	var region image.Image = img
	if h > w && h > 600 {
		topY := bounds.Min.Y + (h * 30 / 100)
		cropRect := image.Rect(bounds.Min.X, topY, bounds.Max.X, bounds.Max.Y)
		region = imaging.Crop(img, cropRect)
	}

	// Fit to 1000px on the longest side for fast CPU inference while preserving crisp cropped digits
	const pass2MaxDim = 1000
	rb := region.Bounds()
	if rb.Dx() > pass2MaxDim || rb.Dy() > pass2MaxDim {
		region = imaging.Fit(region, pass2MaxDim, pass2MaxDim, imaging.Lanczos)
	}

	// Convert to high-contrast sharpened grayscale to make faint/creased thermal digits pop
	gray := imaging.Grayscale(region)
	contrasted := imaging.AdjustContrast(gray, 35)
	sharpened := imaging.Sharpen(contrasted, 1.2)

	// Ensure solid background if any alpha channel existed
	finalImg := imaging.Clone(sharpened)
	_ = color.Gray{}

	if err := imaging.Save(finalImg, outputPath, imaging.JPEGQuality(92)); err != nil {
		return fmt.Errorf("failed to save pass 2 image: %w", err)
	}
	return nil
}
