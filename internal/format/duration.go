// Package format provides human-readable formatting helpers for CLI output.
package format

import (
	"fmt"
	"time"
)

// Duration formats d for display: sub-second values as whole milliseconds,
// values under a minute with one decimal second, and longer values as minutes
// and zero-padded seconds. Negative durations render as 0ms.
func Duration(d time.Duration) string {
	switch {
	case d < 0:
		return "0ms"
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	default:
		totalSeconds := int(d / time.Second)
		return fmt.Sprintf("%dm%02ds", totalSeconds/60, totalSeconds%60)
	}
}
