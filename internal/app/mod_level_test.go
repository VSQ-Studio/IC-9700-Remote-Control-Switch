package app

import "testing"

func TestModLevelPercentConversion(t *testing.T) {
	cases := []struct {
		raw     int
		percent int
	}{
		{0, 0},
		{128, 50},
		{255, 100},
		{-5, 0},
		{300, 100},
	}
	for _, tc := range cases {
		if got := modLevelToPercent(tc.raw); got != tc.percent {
			t.Errorf("modLevelToPercent(%d) = %d, want %d", tc.raw, got, tc.percent)
		}
	}
}

func TestModLevelRawConversion(t *testing.T) {
	cases := []struct {
		percent int
		raw     int
	}{
		{0, 0},
		{50, 128},
		{100, 255},
		{-5, 0},
		{120, 255},
	}
	for _, tc := range cases {
		if got := modLevelToRaw(tc.percent); got != tc.raw {
			t.Errorf("modLevelToRaw(%d) = %d, want %d", tc.percent, got, tc.raw)
		}
	}
}
