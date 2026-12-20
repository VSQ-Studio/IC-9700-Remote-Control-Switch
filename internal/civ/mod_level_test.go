package civ

import (
	"bytes"
	"testing"
)

func TestModLevelSelectorsAreModelSpecific(t *testing.T) {
	tests := []struct {
		model RadioModel
		input ModLevelInput
		want  []byte
	}{
		{ModelIC9700, ModLevelACC, []byte{0x1A, 0x05, 0x01, 0x12}},
		{ModelIC9700, ModLevelUSB, []byte{0x1A, 0x05, 0x01, 0x13}},
		{ModelIC9700, ModLevelLAN, []byte{0x1A, 0x05, 0x01, 0x14}},
		{ModelIC705, ModLevelUSB, []byte{0x1A, 0x05, 0x01, 0x16}},
		{ModelIC705, ModLevelWLAN, []byte{0x1A, 0x05, 0x01, 0x17}},
	}
	for _, tc := range tests {
		got, err := modLevelSelector(tc.model, tc.input)
		if err != nil {
			t.Fatalf("modLevelSelector(%s, %s): %v", tc.model, tc.input, err)
		}
		if !bytes.Equal(got, tc.want) {
			t.Errorf("selector for %s/%s = % X, want % X", tc.model, tc.input, got, tc.want)
		}
	}
}

func TestModLevelSelectorsRejectUnsupportedInputs(t *testing.T) {
	if _, err := modLevelSelector(ModelIC9700, ModLevelWLAN); err == nil {
		t.Fatal("IC-9700 must not expose WLAN MOD level")
	}
	if _, err := modLevelSelector(ModelIC705, ModLevelACC); err == nil {
		t.Fatal("IC-705 must not expose ACC MOD level")
	}
	if _, err := modLevelSelector(ModelIC705, ModLevelLAN); err == nil {
		t.Fatal("IC-705 must not expose LAN MOD level")
	}
}

func TestParseSelectorBCD255(t *testing.T) {
	selector := []byte{0x1A, 0x05, 0x01, 0x12}
	frame := []byte{0xFE, 0xFE, 0xE0, 0xA2, 0x1A, 0x05, 0x01, 0x12, 0x02, 0x55, 0xFD}
	got, err := parseSelectorBCD255(frame, selector, "ACC MOD Level")
	if err != nil || got != 255 {
		t.Fatalf("parseSelectorBCD255() = %d, %v; want 255", got, err)
	}
	badSelector := []byte{0x1A, 0x05, 0x01, 0x13}
	if _, err := parseSelectorBCD255(frame, badSelector, "USB MOD Level"); err == nil {
		t.Fatal("mismatched selector must be rejected")
	}
	badBCD := []byte{0xFE, 0xFE, 0xE0, 0xA2, 0x1A, 0x05, 0x01, 0x12, 0x03, 0x00, 0xFD}
	if _, err := parseSelectorBCD255(badBCD, selector, "ACC MOD Level"); err == nil {
		t.Fatal("BCD values above 0255 must be rejected")
	}
}

func TestModLevelWriteFrames(t *testing.T) {
	for _, tc := range []struct {
		model RadioModel
		input ModLevelInput
		want  []byte
	}{
		{ModelIC9700, ModLevelACC, []byte{0xFE, 0xFE, 0xA2, 0xE0, 0x1A, 0x05, 0x01, 0x12, 0x01, 0x28, 0xFD}},
		{ModelIC9700, ModLevelUSB, []byte{0xFE, 0xFE, 0xA2, 0xE0, 0x1A, 0x05, 0x01, 0x13, 0x01, 0x28, 0xFD}},
		{ModelIC9700, ModLevelLAN, []byte{0xFE, 0xFE, 0xA2, 0xE0, 0x1A, 0x05, 0x01, 0x14, 0x01, 0x28, 0xFD}},
		{ModelIC705, ModLevelUSB, []byte{0xFE, 0xFE, 0xA4, 0xE0, 0x1A, 0x05, 0x01, 0x16, 0x01, 0x28, 0xFD}},
		{ModelIC705, ModLevelWLAN, []byte{0xFE, 0xFE, 0xA4, 0xE0, 0x1A, 0x05, 0x01, 0x17, 0x01, 0x28, 0xFD}},
	} {
		selector, err := modLevelSelector(tc.model, tc.input)
		if err != nil {
			t.Fatal(err)
		}
		command := append(append([]byte(nil), selector...), encodeBCD255(128)...)
		got := BuildFrameForAddress(mustRadioAddress(t, tc.model), command...)
		if !bytes.Equal(got, tc.want) {
			t.Errorf("%s/%s write frame = % X, want % X", tc.model, tc.input, got, tc.want)
		}
	}
}

func mustRadioAddress(t *testing.T, model RadioModel) byte {
	t.Helper()
	profile, err := profileForModel(model)
	if err != nil {
		t.Fatal(err)
	}
	return profile.address
}
