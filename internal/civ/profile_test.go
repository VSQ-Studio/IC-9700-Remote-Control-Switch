package civ

import (
    "bytes"
    "testing"
)

func TestRadioProfilesAndFrameAddress(t *testing.T) {
    tests := []struct {
        model RadioModel
        addr  byte
        off   byte
        data  byte
        usb   byte
        wlan  byte
    }{
        {ModelIC9700, 0xA2, 0x15, 0x16, 0x05, 0x00},
        {ModelIC705, 0xA4, 0x18, 0x19, 0x09, 0x14},
    }
    for _, tc := range tests {
        profile, err := profileForModel(tc.model)
        if err != nil {
            t.Fatalf("profile %s: %v", tc.model, err)
        }
        if profile.address != tc.addr || profile.dataOffSub != tc.off ||
            profile.dataModSub != tc.data || profile.usbOutputSub != tc.usb {
            t.Fatalf("unexpected profile for %s: %+v", tc.model, profile)
        }
        if tc.model == ModelIC705 && (!profile.supportsWLAN || profile.wlanOutputSub != tc.wlan) {
            t.Fatalf("unexpected IC-705 WLAN profile: %+v", profile)
        }
        got := BuildFrameForAddress(profile.address, 0x03)
        want := []byte{0xFE, 0xFE, tc.addr, 0xE0, 0x03, 0xFD}
        if !bytes.Equal(got, want) {
            t.Fatalf("frame %s: % X want % X", tc.model, got, want)
        }
    }
}

func TestIC705InputMapping(t *testing.T) {
    c := NewClient()
    if err := c.SetModel(ModelIC705); err != nil {
        t.Fatal(err)
    }
    for _, tc := range []struct {
        input ModInput
        raw   byte
    }{
        {ModMIC, 0x00},
        {ModUSB, 0x01},
        {ModMICUSB, 0x02},
        {ModWLAN, 0x03},
    } {
        got, err := c.encodeModInput(tc.input)
        if err != nil || got != tc.raw {
            t.Fatalf("encode %s = %02X, %v; want %02X", tc.input, got, err, tc.raw)
        }
        decoded, ok := c.decodeModInput(tc.raw)
        if !ok || decoded != tc.input {
            t.Fatalf("decode %02X = %s, %v; want %s", tc.raw, decoded, ok, tc.input)
        }
    }
    if _, err := c.encodeModInput(ModLAN); err == nil {
        t.Fatal("IC-705 must reject IC-9700 LAN input")
    }
}

func TestIC705ReadbackAndResponseAddress(t *testing.T) {
    // CI-V reply direction is E0 -> A4, followed by the IC-705 selector.
    reply := []byte{0xFE, 0xFE, 0xE0, 0xA4, 0x1A, 0x05, 0x01, 0x18, 0x03, 0xFD}
    value, err := parseReadByte(reply, cmdSettings, 0x18, "IC-705 DATA OFF MOD")
    if err != nil {
        t.Fatalf("parse IC-705 response: %v", err)
    }
    if value != 0x03 {
        t.Fatalf("readback value = %02X, want 03", value)
    }
    if !isResponseForAddress(reply, 0xA4, cmdSettings, subSettings, 0x01, 0x18) {
        t.Fatal("IC-705 reply was not recognized for A4")
    }
    if isResponseForAddress(reply, 0xA2, cmdSettings, subSettings, 0x01, 0x18) {
        t.Fatal("IC-705 reply must not match IC-9700 address A2")
    }
    ack := []byte{0xFE, 0xFE, 0xE0, 0xA4, 0xFB, 0xFD}
    ng := []byte{0xFE, 0xFE, 0xE0, 0xA4, 0xFA, 0xFD}
    if !isACKForAddress(ack, 0xA4) || !isNGForAddress(ng, 0xA4) {
        t.Fatal("IC-705 ACK/NG address handling failed")
    }
}

func TestRadioModelCannotChangeWhileConnected(t *testing.T) {
    c := NewClient()
    c.portName = "COM-test" // Simulate an active serial session without opening hardware.
    if err := c.SetModel(ModelIC705); err == nil {
        t.Fatal("model change must fail while connected")
    }
}
