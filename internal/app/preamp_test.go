package app

import "testing"

func TestUpdatePreampSelectionBitPreservesOtherControl(t *testing.T) {
	cases := []struct {
		name    string
		current byte
		control string
		enabled bool
		want    byte
	}{
		{"enable internal only", 0x00, "internal", true, 0x01},
		{"enable external only", 0x00, "external", true, 0x02},
		{"enable internal preserves external", 0x02, "internal", true, 0x03},
		{"disable internal preserves external", 0x03, "internal", false, 0x02},
		{"disable external preserves internal", 0x03, "external", false, 0x01},
		{"disable both across calls", 0x01, "external", false, 0x01},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := updatePreampSelectionBit(tc.current, tc.control, tc.enabled)
			if err != nil {
				t.Fatalf("updatePreampSelectionBit() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("updatePreampSelectionBit() = %02X, want %02X", got, tc.want)
			}
		})
	}
}

func TestUpdatePreampSelectionBitRejectsUnknownControl(t *testing.T) {
	if _, err := updatePreampSelectionBit(0x00, "bias", true); err == nil {
		t.Fatal("expected unknown control to be rejected")
	}
}
