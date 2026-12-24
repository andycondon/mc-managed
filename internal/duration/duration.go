// Package duration reads a length of time as the owner of the server writes it in a
// setting.
package duration

import (
	"strconv"
	"strings"
	"time"
)

// Parse reads a number of days, such as 30d, or what time.ParseDuration reads, such
// as 36h.
func Parse(value string) (time.Duration, error) {
	days, ok := strings.CutSuffix(value, "d")
	if !ok {
		return time.ParseDuration(value)
	}
	n, err := strconv.ParseUint(days, 10, 16) // 16 bits, so that no number of days overflows a Duration
	return time.Duration(n) * 24 * time.Hour, err
}
