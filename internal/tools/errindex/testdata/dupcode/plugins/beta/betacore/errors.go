// A core under a plugin tree declaring the short code the package under pkg
// already declares.
package betacore

import cerrors "example.test/dupcode/pkg/errors"

func ErrBeta() error { return errBeta }

var errBeta = cerrors.Register("beta-betacore/second", cerrors.Meta{
	ShortCode: "E9201",
	Message:   "declared under a plugin tree",
})
