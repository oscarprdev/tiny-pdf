//go:build !linux && !darwin

package native

// Elsewhere there is no way to shut a tool in, so none is run.

func guard() int            { return 1 }
func toolExec([]string) int { return 1 }
func probe() int            { return 1 }

// Harden does nothing here.
func Harden() {}
