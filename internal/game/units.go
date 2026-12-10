// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"fmt"
	"strconv"
)

// formatSize writes a size kept in MB the way the game says it: in MB, GB or
// TB, whichever reads shortest, with a tenth where it is not whole.
func formatSize(mb int) string {
	switch {
	case mb >= 1_000_000:
		return scaled(mb, 1_000_000, "TB")
	case mb >= 1000:
		return scaled(mb, 1000, "GB")
	}
	return fmt.Sprintf("%d MB", mb)
}

// formatSpeed writes a speed kept in Mbps the way the game says it: in Mbps,
// Gbps or Tbps.
func formatSpeed(mbps int) string {
	switch {
	case mbps >= 1_000_000:
		return scaled(mbps, 1_000_000, "Tbps")
	case mbps >= 1000:
		return scaled(mbps, 1000, "Gbps")
	}
	return fmt.Sprintf("%d Mbps", mbps)
}

// scaled writes an amount in a unit of size of what it is counted in, with a
// tenth where it is not whole.
func scaled(amount, size int, unit string) string {
	tenths := (amount*10 + size/2) / size
	if tenths%10 == 0 {
		return fmt.Sprintf("%d %s", tenths/10, unit)
	}
	return strconv.FormatFloat(float64(tenths)/10, 'f', 1, 64) + " " + unit
}
