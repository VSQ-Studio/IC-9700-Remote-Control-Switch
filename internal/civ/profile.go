package civ

import (
	"errors"
	"fmt"
	"strings"
)

// RadioModel identifies the CI-V command profile used by a physical radio.
type RadioModel string

const (
	ModelIC9700 RadioModel = "IC-9700"
	ModelIC705  RadioModel = "IC-705"
)

type radioProfile struct {
	model         RadioModel
	address       byte
	dataOffSub    byte
	dataModSub    byte
	usbOutputSub  byte
	wlanOutputSub byte
	supportsWLAN  bool
}

func profileForModel(model RadioModel) (radioProfile, error) {
	switch RadioModel(strings.ToUpper(strings.TrimSpace(string(model)))) {
	case ModelIC9700:
		return radioProfile{
			model: ModelIC9700, address: 0xA2,
			dataOffSub: 0x15, dataModSub: 0x16, usbOutputSub: 0x05,
		}, nil
	case ModelIC705:
		return radioProfile{
			model: ModelIC705, address: 0xA4,
			dataOffSub: 0x18, dataModSub: 0x19, usbOutputSub: 0x09,
			wlanOutputSub: 0x14, supportsWLAN: true,
		}, nil
	default:
		return radioProfile{}, fmt.Errorf("unsupported radio model %q", model)
	}
}

func BuildFrameForAddress(radioAddress byte, cmd ...byte) []byte {
	frame := make([]byte, 0, len(cmd)+5)
	frame = append(frame, 0xFE, 0xFE, radioAddress, ControllerAddress)
	frame = append(frame, cmd...)
	frame = append(frame, 0xFD)
	return frame
}

func (c *Client) SetModel(model RadioModel) error {
	profile, err := profileForModel(model)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.port != nil || c.skycatConn != nil || c.wifi != nil || c.portName != "" {
		return errors.New("disconnect before changing radio model")
	}
	c.model = profile.model
	c.lastTX, c.lastRX = nil, nil
	return nil
}

func (c *Client) Model() RadioModel {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.model == "" {
		return ModelIC9700
	}
	return c.model
}

func (c *Client) profileLocked() radioProfile {
	profile, err := profileForModel(c.model)
	if err != nil {
		profile, _ = profileForModel(ModelIC9700)
	}
	return profile
}

func (c *Client) buildFrameLocked(cmd ...byte) []byte {
	return BuildFrameForAddress(c.profileLocked().address, cmd...)
}

func (c *Client) profile() radioProfile {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.profileLocked()
}

func isSupportedRadioAddress(address byte) bool {
	return address == 0xA2 || address == 0xA4
}

func (c *Client) encodeModInput(input ModInput) (byte, error) {
	if c.Model() == ModelIC705 {
		switch input {
		case ModMIC:
			return 0x00, nil
		case ModUSB:
			return 0x01, nil
		case ModMICUSB:
			return 0x02, nil
		case ModWLAN:
			return 0x03, nil
		default:
			return 0, fmt.Errorf("input %q is not supported by IC-705", input)
		}
	}
	if input > ModLAN {
		return 0, errors.New("invalid DATA input")
	}
	return byte(input), nil
}

func (c *Client) decodeModInput(value byte) (ModInput, bool) {
	if c.Model() == ModelIC705 {
		switch value {
		case 0x00:
			return ModMIC, true
		case 0x01:
			return ModUSB, true
		case 0x02:
			return ModMICUSB, true
		case 0x03:
			return ModWLAN, true
		default:
			return ModInput(value), false
		}
	}
	return ParseModInput(value)
}
