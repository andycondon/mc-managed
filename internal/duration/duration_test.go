package duration

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"30d":    30 * 24 * time.Hour,
		"0d":     0,
		"65535d": 65535 * 24 * time.Hour,
		"36h":    36 * time.Hour,
		"1h30m":  90 * time.Minute,
		"-1h":    -time.Hour,
	} {
		if got, err := Parse(value); err != nil || got != want {
			t.Errorf("%q: got %v, %v, want %v", value, got, err, want)
		}
	}
}

func TestParseRefusesWhatIsNoLengthOfTime(t *testing.T) {
	for _, value := range []string{"", "d", "30", "a month", "1.5d", "-1d", "1d12h", "65536d", "99999999999999d"} {
		if got, err := Parse(value); err == nil {
			t.Errorf("%q: got %v, want an error", value, got)
		}
	}
}
