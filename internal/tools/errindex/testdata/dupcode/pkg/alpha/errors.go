// A package under pkg/ declaring a condition; the plugin core beside it in the
// fixture declares the same short code, and no binary links the two together.
package alpha

import cerrors "example.test/dupcode/pkg/errors"

func ErrAlpha() error { return errAlpha }

var errAlpha = cerrors.Register("alpha/first", cerrors.Meta{
	ShortCode: "E9201",
	Message:   "declared under pkg",
})
