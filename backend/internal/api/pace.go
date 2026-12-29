package api

import "time"

// pace is what a transfer must keep up with: never silent for longer than idle
// and, after grace, at least minRate bytes a second on average, for max at the
// longest. A slow but steady sender gets through; a stalled one does not.
type pace struct {
	idle, grace time.Duration
	minRate     int
	max         time.Duration
}
