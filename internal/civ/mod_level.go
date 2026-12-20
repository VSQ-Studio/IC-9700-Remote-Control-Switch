package civ

import (
	"context"
	"fmt"
	"strings"
)

// ModLevelInput identifies an independent microphone/modulation input level.
// The available inputs differ between the IC-9700 and IC-705.
type ModLevelInput string

const (
	ModLevelACC  ModLevelInput = "ACC"
	ModLevelUSB  ModLevelInput = "USB"
	ModLevelLAN  ModLevelInput = "LAN"
	ModLevelWLAN ModLevelInput = "WLAN"
)

// ModLevelInputs returns the controls documented for the selected radio.
func (c *Client) ModLevelInputs() []ModLevelInput {
	if c.Model() == ModelIC705 {
		return []ModLevelInput{ModLevelUSB, ModLevelWLAN}
	}
	return []ModLevelInput{ModLevelACC, ModLevelUSB, ModLevelLAN}
}

func modLevelSelector(model RadioModel, input ModLevelInput) ([]byte, error) {
	input = ModLevelInput(strings.ToUpper(strings.TrimSpace(string(input))))
	var sub byte
	switch model {
	case ModelIC9700:
		switch input {
		case ModLevelACC:
			sub = 0x12 // 1A 05 0112: ACC MOD Level
		case ModLevelUSB:
			sub = 0x13 // 1A 05 0113: USB MOD Level
		case ModLevelLAN:
			sub = 0x14 // 1A 05 0114: LAN MOD Level
		default:
			return nil, fmt.Errorf("MOD level input %q is not supported by IC-9700", input)
		}
	case ModelIC705:
		switch input {
		case ModLevelUSB:
			sub = 0x16 // 1A 05 0116: USB MOD Level
		case ModLevelWLAN:
			sub = 0x17 // 1A 05 0117: WLAN MOD Level
		default:
			return nil, fmt.Errorf("MOD level input %q is not supported by IC-705", input)
		}
	default:
		return nil, fmt.Errorf("unsupported radio model %q", model)
	}
	return []byte{0x1A, 0x05, 0x01, sub}, nil
}

// GetModLevel reads a model-specific MOD Input level. The radio reports a
// four-digit BCD value from 0000 through 0255.
func (c *Client) GetModLevel(ctx context.Context, input ModLevelInput) (int, error) {
	selector, err := modLevelSelector(c.Model(), input)
	if err != nil {
		return 0, err
	}
	frame, err := c.sendRead(ctx, selector...)
	if err != nil {
		return 0, err
	}
	return parseSelectorBCD255(frame, selector, string(input)+" MOD Level")
}

// SetModLevel writes a model-specific MOD Input level using the documented
// four-digit BCD range 0000..0255.
func (c *Client) SetModLevel(ctx context.Context, input ModLevelInput, raw int) error {
	if raw < 0 || raw > 255 {
		return fmt.Errorf("MOD level out of range: %d (expected 0..255)", raw)
	}
	selector, err := modLevelSelector(c.Model(), input)
	if err != nil {
		return err
	}
	command := append(append([]byte(nil), selector...), encodeBCD255(raw)...)
	return c.sendSet(ctx, command...)
}

func parseSelectorBCD255(frame, selector []byte, label string) (int, error) {
	if len(frame) < len(selector)+7 {
		return 0, fmt.Errorf("invalid %s response: %s", label, FormatFrame(frame))
	}
	if frame[0] != 0xFE || frame[1] != 0xFE || frame[2] != ControllerAddress || !isSupportedRadioAddress(frame[3]) {
		return 0, fmt.Errorf("invalid CI-V address in %s response: %s", label, FormatFrame(frame))
	}
	if len(frame) < 4+len(selector)+2+1 || len(frame)-1 != len(selector)+6 ||
		!equalBytes(frame[4:4+len(selector)], selector) {
		return 0, fmt.Errorf("unexpected %s response: %s", label, FormatFrame(frame))
	}
	if frame[len(frame)-1] != 0xFD {
		return 0, fmt.Errorf("invalid %s response terminator: %s", label, FormatFrame(frame))
	}
	hi, lo := frame[len(frame)-3], frame[len(frame)-2]
	for _, b := range []byte{hi, lo} {
		if b>>4 > 9 || b&0x0F > 9 {
			return 0, fmt.Errorf("invalid %s BCD value: %s", label, FormatFrame(frame))
		}
	}
	value := int(hi>>4)*1000 + int(hi&0x0F)*100 + int(lo>>4)*10 + int(lo&0x0F)
	if value > 255 {
		return 0, fmt.Errorf("%s value out of range: %d", label, value)
	}
	return value, nil
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
