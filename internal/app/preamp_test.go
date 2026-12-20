package app

import "testing"

func TestPreampBand9700(t *testing.T) {
	cases := []struct {
		frequency uint64
		want      string
	}{
		{144000000, "144M"},
		{146520000, "144M"},
		{420000000, "430M"},
		{433500000, "430M"},
		{450000000, "430M"},
		{1240000000, "1200M"},
		{1296000000, "1200M"},
		{7100000, ""},
	}
	for _, tc := range cases {
		if got := preampBand9700(tc.frequency); got != tc.want {
			t.Errorf("preampBand9700(%d) = %q, want %q", tc.frequency, got, tc.want)
		}
	}
}

func TestPreampBand705(t *testing.T) {
	cases := []struct {
		frequency uint64
		want      string
	}{
		{145000000, "144M"},
		{433000000, "430M"},
		{7100000, "HF / 50M / 其他"},
		{50000000, "HF / 50M / 其他"},
	}
	for _, tc := range cases {
		if got := preampBand705(tc.frequency); got != tc.want {
			t.Errorf("preampBand705(%d) = %q, want %q", tc.frequency, got, tc.want)
		}
	}
}
