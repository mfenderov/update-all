package format

import (
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		name string
		d    time.Duration
		want string
	}{
		{name: "zero", d: 0, want: "0ms"},
		{name: "negative", d: -5 * time.Millisecond, want: "0ms"},
		{name: "sub-second", d: 400 * time.Millisecond, want: "400ms"},
		{name: "under one second", d: 999 * time.Millisecond, want: "999ms"},
		{name: "one decimal seconds", d: 1500 * time.Millisecond, want: "1.5s"},
		{name: "just under a minute", d: 59900 * time.Millisecond, want: "59.9s"},
		{name: "rounds down at half tenth", d: 59*time.Second + 949*time.Millisecond, want: "59.9s"},
		{name: "rounds up to minute clamp", d: 59*time.Second + 950*time.Millisecond, want: "1m00s"},
		{name: "clamps just below minute", d: 59*time.Second + 999*time.Millisecond, want: "1m00s"},
		{name: "exactly one minute", d: 60 * time.Second, want: "1m00s"},
		{name: "minutes and seconds", d: 125 * time.Second, want: "2m05s"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Duration(tc.d); got != tc.want {
				t.Fatalf("Duration(%v) = %q, want %q", tc.d, got, tc.want)
			}
		})
	}
}
