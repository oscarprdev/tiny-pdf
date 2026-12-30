//go:build linux && !amd64 && !arm64

package native

import "errors"

func filterCalls(bool) error { return errors.New("not written for this processor") }
