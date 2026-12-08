// Package media describes the validated presentation geometry of cached media.
package media

import "image"

// Subpixels preserves the exact dimensions of anamorphic video when an axis is
// fractional in square pixels. A zero value denotes whole-pixel dimensions.
type Subpixels struct {
	Width, Height, PerPixel int64
}

type Size struct {
	image.Point
	CodedSize image.Point
	Subpixels Subpixels
}
