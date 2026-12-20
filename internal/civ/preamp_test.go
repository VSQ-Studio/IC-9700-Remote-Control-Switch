package civ

import (
	"bytes"
	"testing"
)

func TestExternalPreampBiasSubcommand(t *testing.T) {
	cases := []struct {
		band string
		want byte
	}{
		{"144M", 0x93},
		{"144", 0x93},
		{"430M", 0x94},
		{"1200M", 0x95},
		{"1.2G", 0x95},
	}
	for _, tc := range cases {
		got, err := externalPreampBiasSubcommand(tc.band)
		if err != nil {
			t.Fatalf("externalPreampBiasSubcommand(%q): %v", tc.band, err)
		}
		if got != tc.want {
			t.Fatalf("externalPreampBiasSubcommand(%q) = %02X, want %02X", tc.band, got, tc.want)
		}
	}
	if _, err := externalPreampBiasSubcommand("50M"); err == nil {
		t.Fatal("expected unsupported band to return an error")
	}
}

func TestIs144Or430MHz(t *testing.T) {
	cases := []struct {
		hz   uint64
		want bool
	}{
		{144000000, true},
		{146520000, true},
		{148000000, true},
		{143999999, false},
		{420000000, true},
		{433000000, true},
		{450000000, true},
		{419999999, false},
		{450000001, false},
		{7100000, false},
	}
	for _, tc := range cases {
		if got := is144Or430MHz(tc.hz); got != tc.want {
			t.Errorf("is144Or430MHz(%d) = %v, want %v", tc.hz, got, tc.want)
		}
	}
}

func TestPreampCIFrames(t *testing.T) {
	read := BuildFrame(0x16, 0x02)
	wantRead := []byte{0xFE, 0xFE, 0xA2, 0xE0, 0x16, 0x02, 0xFD}
	if !bytes.Equal(read, wantRead) {
		t.Fatalf("preamp read frame = % X, want % X", read, wantRead)
	}

	write := BuildFrameForAddress(0xA4, 0x16, 0x02, 0x01)
	wantWrite := []byte{0xFE, 0xFE, 0xA4, 0xE0, 0x16, 0x02, 0x01, 0xFD}
	if !bytes.Equal(write, wantWrite) {
		t.Fatalf("IC-705 preamp write frame = % X, want % X", write, wantWrite)
	}

	biasWrite := BuildFrame(0x1A, 0x05, 0x00, 0x95, 0x01)
	wantBiasWrite := []byte{0xFE, 0xFE, 0xA2, 0xE0, 0x1A, 0x05, 0x00, 0x95, 0x01, 0xFD}
	if !bytes.Equal(biasWrite, wantBiasWrite) {
		t.Fatalf("1200M bias write frame = % X, want % X", biasWrite, wantBiasWrite)
	}
}

func TestParseWordSettingByte(t *testing.T) {
	frame := []byte{0xFE, 0xFE, 0xE0, 0xA2, 0x1A, 0x05, 0x00, 0x94, 0x01, 0xFD}
	got, err := parseWordSettingByte(frame, 0x1A, 0x05, 0x00, 0x94, "430M bias")
	if err != nil {
		t.Fatalf("parseWordSettingByte failed: %v", err)
	}
	if got != 0x01 {
		t.Fatalf("parsed value = %02X, want 01", got)
	}

	if _, err := parseWordSettingByte(frame, 0x1A, 0x05, 0x00, 0x93, "144M bias"); err == nil {
		t.Fatal("expected selector mismatch to return an error")
	}
}
