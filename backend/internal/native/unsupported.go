//go:build !linux && !darwin

package native

import "os"

// Elsewhere there is no way to shut a tool in, so none is run.

func guard([]string) int    { return 1 }
func toolExec([]string) int { return 1 }
func probe() int            { return 1 }

func removeFolder(dir string) { os.RemoveAll(dir) }

// Harden does nothing here.
func Harden() {}
