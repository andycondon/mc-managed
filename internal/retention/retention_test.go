package retention_test

import (
	"testing"

	"github.com/andycondon/mc-managed/internal/retention"
)

func TestCount(t *testing.T) {
	for _, tt := range []struct {
		value string
		least int
		want  int
		fails string
	}{
		{"0", 0, 0, ""},
		{"-1", 0, 0, `is "-1": use a whole number from 0 to 65535`},
		{"1", 1, 1, ""},
		{"0", 1, 0, `is "0": use a whole number from 1 to 65535`},
		{"65535", 1, 65535, ""},
		{"65536", 1, 0, `is "65536": use a whole number from 1 to 65535`},
		{"", 0, 0, `is "": use a whole number from 0 to 65535`},
		{"+7", 0, 0, `is "+7": use a whole number from 0 to 65535`},
		{"7.0", 0, 0, `is "7.0": use a whole number from 0 to 65535`},
		{"many", 0, 0, `is "many": use a whole number from 0 to 65535`},
	} {
		got, err := retention.Count(tt.value, tt.least)
		var message string
		if err != nil {
			message = err.Error()
		}
		if got != tt.want || message != tt.fails {
			t.Errorf("Count(%q, %d): got %d, %q, want %d, %q", tt.value, tt.least, got, message, tt.want, tt.fails)
		}
	}
}
