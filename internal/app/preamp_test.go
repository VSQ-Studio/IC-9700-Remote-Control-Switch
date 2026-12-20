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

func TestDisconnectedControlWindowsExposeSelectedModelControls(t *testing.T) {
	cases := []struct {
		model         string
		wantBands     []string
		wantModInputs []string
	}{
		{
			model:         "IC-9700",
			wantBands:     []string{"144M", "430M", "1200M"},
			wantModInputs: []string{"ACC", "USB", "LAN"},
		},
		{
			model:         "IC-705",
			wantBands:     nil,
			wantModInputs: []string{"USB", "WLAN"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.model, func(t *testing.T) {
			app := NewApp()
			if err := app.SetRadioModel(tc.model); err != nil {
				t.Fatalf("SetRadioModel(%q): %v", tc.model, err)
			}

			preamp := app.GetPreampWindowState()
			if preamp.Connected || preamp.Model != tc.model {
				t.Fatalf("unexpected disconnected preamp state: %+v", preamp)
			}
			if len(preamp.Bands) != len(tc.wantBands) {
				t.Fatalf("preamp bands = %d, want %d", len(preamp.Bands), len(tc.wantBands))
			}
			for i, want := range tc.wantBands {
				if preamp.Bands[i].Band != want || preamp.Bands[i].BiasKnown {
					t.Fatalf("preamp band[%d] = %+v, want %s with unknown state", i, preamp.Bands[i], want)
				}
			}
			if preamp.PreampKnown || preamp.ExternalKnown {
				t.Fatal("disconnected preamp values must remain unknown")
			}

			modLevel := app.GetModLevelWindowState()
			if modLevel.Connected || modLevel.Model != tc.model {
				t.Fatalf("unexpected disconnected MOD Level state: %+v", modLevel)
			}
			if len(modLevel.Levels) != len(tc.wantModInputs) {
				t.Fatalf("MOD Level rows = %d, want %d", len(modLevel.Levels), len(tc.wantModInputs))
			}
			for i, want := range tc.wantModInputs {
				item := modLevel.Levels[i]
				if item.Input != want || item.Known || item.Level != -1 || item.Raw != -1 {
					t.Fatalf("MOD Level row[%d] = %+v, want %s with unknown value", i, item, want)
				}
			}
		})
	}
}
