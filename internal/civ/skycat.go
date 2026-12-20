package civ

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// The dedicated SkyCAT auxiliary port is deliberately NOT the generic rigctl
// port. Both supported radios use a strict model-specific ASCII allowlist; the
// server serializes each request with the other SkyCAT clients.
type skycatSetting struct {
	model    RadioModel
	name     string
	selector []byte
	size     int
	writable bool
}

// The dedicated SkyCAT auxiliary endpoint is a per-model allowlist. The same
// logical setting can have different CI-V selectors on different radios.
var skycatSettings = []skycatSetting{
	// IC-9700 selectors.
	{ModelIC9700, "DATA_OFF", []byte{0x1A, 0x05, 0x01, 0x15}, 1, true},
	{ModelIC9700, "DATA_MOD", []byte{0x1A, 0x05, 0x01, 0x16}, 1, true},
	{ModelIC9700, "USB_OUTPUT", []byte{0x1A, 0x05, 0x01, 0x05}, 1, true},
	{ModelIC9700, "PREAMP", []byte{0x16, 0x02}, 1, true},
	{ModelIC9700, "PREAMP_BIAS_144", []byte{0x1A, 0x05, 0x00, 0x93}, 1, true},
	{ModelIC9700, "PREAMP_BIAS_430", []byte{0x1A, 0x05, 0x00, 0x94}, 1, true},
	{ModelIC9700, "PREAMP_BIAS_1200", []byte{0x1A, 0x05, 0x00, 0x95}, 1, true},
	{ModelIC9700, "MOD_LEVEL_ACC", []byte{0x1A, 0x05, 0x01, 0x12}, 2, true},
	{ModelIC9700, "MOD_LEVEL_USB", []byte{0x1A, 0x05, 0x01, 0x13}, 2, true},
	{ModelIC9700, "MOD_LEVEL_LAN", []byte{0x1A, 0x05, 0x01, 0x14}, 2, true},
	{ModelIC9700, "COMP", []byte{0x16, 0x44}, 1, true},
	{ModelIC9700, "COMP_LEVEL", []byte{0x14, 0x0E}, 2, true},
	{ModelIC9700, "KEY_SPEED", []byte{0x14, 0x0C}, 2, true},
	{ModelIC9700, "RF_POWER", []byte{0x14, 0x0A}, 2, true},
	{ModelIC9700, "SAT_MODE", []byte{0x16, 0x5A}, 1, false},

	// IC-705 selectors. PREAMP 16/02 is common to both models, but its
	// accepted value range is validated by the model-aware CI-V client.
	{ModelIC705, "DATA_OFF", []byte{0x1A, 0x05, 0x01, 0x18}, 1, true},
	{ModelIC705, "DATA_MOD", []byte{0x1A, 0x05, 0x01, 0x19}, 1, true},
	{ModelIC705, "USB_OUTPUT", []byte{0x1A, 0x05, 0x01, 0x09}, 1, true},
	{ModelIC705, "PREAMP", []byte{0x16, 0x02}, 1, true},
	{ModelIC705, "MOD_LEVEL_USB", []byte{0x1A, 0x05, 0x01, 0x16}, 2, true},
	{ModelIC705, "MOD_LEVEL_WLAN", []byte{0x1A, 0x05, 0x01, 0x17}, 2, true},
	{ModelIC705, "COMP", []byte{0x16, 0x44}, 1, true},
	{ModelIC705, "COMP_LEVEL", []byte{0x14, 0x0E}, 2, true},
	{ModelIC705, "KEY_SPEED", []byte{0x14, 0x0C}, 2, true},
	{ModelIC705, "RF_POWER", []byte{0x14, 0x0A}, 2, true},
}

func skycatMatch(model RadioModel, cmd []byte, write bool) (skycatSetting, []byte, error) {
	for _, setting := range skycatSettings {
		if setting.model != model {
			continue
		}
		n := len(setting.selector)
		if !write && bytes.Equal(cmd, setting.selector) {
			return setting, nil, nil
		}
		if write && setting.writable && len(cmd) == n+setting.size &&
			bytes.Equal(cmd[:n], setting.selector) {
			return setting, cmd[n:], nil
		}
	}
	return skycatSetting{}, nil,
		fmt.Errorf("SkyCAT auxiliary port does not allow % X for %s (SAT, VFO and tuning remain restricted)", cmd, model)
}

func (c *Client) IsSkyCAT() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.skycatConn != nil
}

// ConnectSkyCAT creates a single auxiliary TCP client on a loopback-only port.
// It never opens or duplicates RS-BA1's virtual COM device.
func (c *Client) ConnectSkyCAT(addr string) error {
	model := c.Model()
	if model != ModelIC9700 && model != ModelIC705 {
		return fmt.Errorf("SkyCAT CI-V transport is not supported for %s", model)
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return fmt.Errorf("SkyCAT address must be host:port: %w", err)
	}
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return errors.New("SkyCAT Switch port is localhost-only")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("invalid SkyCAT TCP port")
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 1500*time.Millisecond)
	if err != nil {
		return fmt.Errorf("connect SkyCAT auxiliary port: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.port != nil {
		_ = c.port.Close()
		c.port = nil
	}
	if c.skycatConn != nil {
		_ = c.skycatConn.Close()
	}
	c.skycatConn = conn
	c.skycatAddr = net.JoinHostPort(host, port)
	c.portName = ""
	c.lastTX, c.lastRX = nil, nil
	if c.wifi != nil {
		_ = c.wifi.Disconnect()
		c.wifi = nil
	}
	c.skycatRawCIV = false
	c.skycatReader = bufio.NewReader(conn)
	// Both radios use the model-aware restricted ASCII auxiliary API. The
	// server owns the one physical CI-V connection and validates each selector.
	reply, err := c.skycatRequestLocked(context.Background(), "PING")
	if err != nil || reply != "PONG" {
		_ = conn.Close()
		c.skycatConn = nil
		c.skycatReader = nil
		c.skycatAddr = ""
		return fmt.Errorf("SkyCAT auxiliary protocol handshake failed (expected PONG, got %q): %v", reply, err)
	}
	return nil
}

func (c *Client) closeSkyCATLocked() {
	if c.skycatConn != nil {
		_ = c.skycatConn.Close()
	}
	c.skycatConn = nil
	c.skycatReader = nil
	c.skycatAddr = ""
	c.skycatRawCIV = false
}

func (c *Client) skycatRequestLocked(ctx context.Context, request string) (string, error) {
	if c.skycatConn == nil {
		return "", errors.New("SkyCAT not connected")
	}
	// SkyCAT may be waiting behind Doppler/CAT commands before a 1.5s
	// radio query begins. Do not time out earlier than the server itself.
	deadline := time.Now().Add(3500 * time.Millisecond)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	conn := c.skycatConn
	if err := conn.SetDeadline(deadline); err != nil {
		return "", err
	}
	// Capture the socket before I/O: errors may clear the client's pointer
	// while deadline cleanup is still deferred.
	defer func() { _ = conn.SetDeadline(time.Time{}) }()
	if _, err := conn.Write([]byte(request + "\n")); err != nil {
		c.closeSkyCATLocked()
		return "", fmt.Errorf("SkyCAT write: %w", err)
	}
	response, err := c.skycatReader.ReadString('\n')
	if err != nil {
		// After a timeout the reply might arrive during the NEXT command.
		// Never reuse this stream: that could apply stale state to the UI.
		c.closeSkyCATLocked()
		return "", fmt.Errorf("SkyCAT response: %w (connection reset to avoid stale replies)", err)
	}
	response = strings.TrimSpace(response)
	if strings.HasPrefix(response, "ERR ") {
		return "", fmt.Errorf("SkyCAT: %s", response)
	}
	return response, nil
}

func (c *Client) skycatReadLocked(ctx context.Context, cmd ...byte) ([]byte, error) {
	if c.skycatRawCIV {
		return c.skycatRawExchangeLocked(ctx, c.buildFrameLocked(cmd...), func(frame []byte) bool {
			return isResponseForAddress(frame, c.profileLocked().address, cmd...) || isNGForAddress(frame, c.profileLocked().address)
		})
	}
	setting, _, err := skycatMatch(c.profileLocked().model, cmd, false)
	if err != nil {
		return nil, err
	}
	c.lastTX = c.buildFrameLocked(cmd...)
	response, err := c.skycatRequestLocked(ctx, "GET "+setting.name)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(response, "VALUE ") {
		return nil, fmt.Errorf("unexpected SkyCAT response %q", response)
	}
	data, err := hex.DecodeString(strings.TrimPrefix(response, "VALUE "))
	if err != nil || len(data) != setting.size {
		return nil, fmt.Errorf("invalid SkyCAT %s readback: %q", setting.name, response)
	}
	// Return exactly the same CI-V reply as the original serial driver so all
	// existing IC-9700 decoders, UI models, and value conversions remain intact.
	frame := append([]byte{0xFE, 0xFE, ControllerAddress, c.profileLocked().address}, cmd...)
	frame = append(frame, data...)
	frame = append(frame, 0xFD)
	c.lastRX = append([]byte(nil), frame...)
	return frame, nil
}

func (c *Client) skycatWriteLocked(ctx context.Context, cmd ...byte) error {
	if c.skycatRawCIV {
		frame, err := c.skycatRawExchangeLocked(ctx, c.buildFrameLocked(cmd...), func(frame []byte) bool {
			return isACKForAddress(frame, c.profileLocked().address) || isNGForAddress(frame, c.profileLocked().address)
		})
		if err != nil {
			return err
		}
		if isNGForAddress(frame, c.profileLocked().address) {
			return errors.New("radio returned NG")
		}
		return nil
	}
	setting, data, err := skycatMatch(c.profileLocked().model, cmd, true)
	if err != nil {
		return err
	}
	c.lastTX = c.buildFrameLocked(cmd...)
	response, err := c.skycatRequestLocked(ctx, "SET "+setting.name+" "+strings.ToUpper(hex.EncodeToString(data)))
	if err != nil {
		return err
	}
	if response != "OK" {
		return fmt.Errorf("unexpected SkyCAT write response %q", response)
	}
	c.lastRX = []byte{0xFE, 0xFE, ControllerAddress, c.profileLocked().address, 0xFB, 0xFD}
	return nil
}

// skycatRawExchangeLocked sends a complete CI-V frame and extracts the matching
// reply from the TCP byte stream. The caller holds Client.mu for the full
// request/reply transaction, preventing interleaved CI-V commands.
func (c *Client) skycatRawExchangeLocked(ctx context.Context, request []byte, match func([]byte) bool) ([]byte, error) {
	if c.skycatConn == nil || !c.skycatRawCIV {
		return nil, errors.New("SkyCAT raw CI-V connection is not active")
	}
	conn := c.skycatConn
	deadline := time.Now().Add(c.readTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		c.closeSkyCATLocked()
		return nil, err
	}
	if n, err := conn.Write(request); err != nil || n != len(request) {
		c.closeSkyCATLocked()
		if err == nil {
			err = errors.New("short TCP write")
		}
		return nil, fmt.Errorf("SkyCAT CI-V write: %w", err)
	}
	var rx bytes.Buffer
	buf := make([]byte, 512)
	for {
		select {
		case <-ctx.Done():
			c.closeSkyCATLocked()
			return nil, fmt.Errorf("SkyCAT CI-V request canceled; connection closed to avoid stale replies: %w", ctx.Err())
		default:
		}
		n, err := conn.Read(buf)
		if n > 0 {
			_, _ = rx.Write(buf[:n])
			if rx.Len() > 8192 {
				c.closeSkyCATLocked()
				return nil, errors.New("SkyCAT CI-V receive buffer exceeded 8 KiB")
			}
			for _, frame := range ExtractFrames(rx.Bytes()) {
				if match(frame) {
					c.lastTX = append([]byte(nil), request...)
					c.lastRX = append([]byte(nil), frame...)
					_ = conn.SetDeadline(time.Time{})
					return frame, nil
				}
			}
		}
		if err != nil {
			c.closeSkyCATLocked()
			return nil, fmt.Errorf("SkyCAT CI-V response: %w (connection closed to avoid stale replies; received % X)", err, rx.Bytes())
		}
	}
}
