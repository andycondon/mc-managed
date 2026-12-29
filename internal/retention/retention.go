// Package retention is what the settings that say which backups to keep may be.
// mcs-guard's backup job reads them to trim the store, and mcsctl reads them from the
// compose file to know what that job keeps, so it uses no code of a program.
package retention

import (
	"fmt"
	"math"
	"strconv"
)

// The least that each of those settings may be.
const (
	LeastDaily       = 1 // MCS_KEEP_DAILY
	LeastWeekly      = 0 // MCS_KEEP_WEEKLY
	LeastMonthly     = 0 // MCS_KEEP_MONTHLY
	LeastReleases    = 1 // MCS_KEEP_RELEASES
	LeastProtectDays = 1 // MCS_PROTECT_FOR, in days
)

// Count reads how many of something to keep, from least to 65535. restic takes -1 as
// all of them, so a number below least is never let through. Its error is what is wrong
// with the value, worded to follow the setting's name.
func Count(value string, least int) (int, error) {
	n, err := strconv.ParseUint(value, 10, 16)
	if err != nil || int(n) < least {
		return 0, fmt.Errorf("is %q: use a whole number from %d to %d", value, least, math.MaxUint16)
	}
	return int(n), nil
}
