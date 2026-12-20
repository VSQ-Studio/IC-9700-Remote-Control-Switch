package civ

// This file implements the IC-705 RS-BA1 WLAN control and serial-CI-V
// transports. The RS-BA1 wire protocol is a proprietary UDP protocol; packet
// layouts here follow the publicly reverse-engineered kappanhang/Rafe
// implementations. RS-BA1 grants serial and audio endpoints together, so
// the audio UDP session is maintained while its audio payload is discarded.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	DefaultRSBA1ControlPort = 50001
	DefaultRSBA1SerialPort  = 50002
	DefaultRSBA1AudioPort   = 50003

	rsba1ConnectTimeout = 1800 * time.Millisecond
	rsba1AuthTimeout    = 5 * time.Second
	rsba1ReadPoll       = 100 * time.Millisecond
	rsba1PingInterval   = 3 * time.Second
	rsba1IdleInterval   = time.Second
	rsba1ReauthInterval = time.Minute
	rsba1MaxCIVLength   = 80
)

type rsba1Session struct {
	conn         *net.UDPConn
	localSID     uint32
	remoteSID    uint32
	gotRemoteSID bool

	writeMu       sync.Mutex
	authMu        sync.Mutex
	seq           uint16
	pingSeq       uint16
	pingInnerSeq  uint16
	authSeq       uint16
	civSeq        uint16
	history       map[uint16][]byte
	lastTrackedAt time.Time
	activity      chan struct{}

	frames chan []byte
	errors chan error
	done   chan struct{}
	wg     sync.WaitGroup
	close  sync.Once
	failed atomic.Bool
}

type RSBA1Client struct {
	host        string
	controlPort int
	serialPort  int
	username    string
	password    string

	control    *rsba1Session
	serial     *rsba1Session
	audio      *rsba1Session
	authID     [6]byte
	reauthStop chan struct{}
	reauthWG   sync.WaitGroup
	closed     bool
	mu         sync.Mutex
}

func newRSBA1Session(host string, port int) (*rsba1Session, error) {
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid RS-BA1 UDP port: %d", port)
	}
	raddr, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("resolve IC-705 address: %w", err)
	}
	conn, err := net.DialUDP("udp4", &net.UDPAddr{Port: port}, raddr)
	if err != nil {
		return nil, fmt.Errorf("open RS-BA1 UDP port %d: %w", port, err)
	}
	laddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || laddr.IP.To4() == nil {
		_ = conn.Close()
		return nil, errors.New("RS-BA1 requires an IPv4 WLAN connection")
	}
	ip := laddr.IP.To4()
	s := &rsba1Session{
		conn:          conn,
		localSID:      binary.BigEndian.Uint32(ip)<<16 | uint32(laddr.Port&0xffff),
		history:       make(map[uint16][]byte),
		seq:           1,
		lastTrackedAt: time.Now(),
		activity:      make(chan struct{}, 1),
		pingInnerSeq:  0x8304,
		frames:        make(chan []byte, 64),
		errors:        make(chan error, 4),
		done:          make(chan struct{}),
	}
	return s, nil
}

func (s *rsba1Session) sendRaw(packet []byte) error {
	if s == nil || s.conn == nil {
		return errors.New("RS-BA1 session is closed")
	}
	_, err := s.conn.Write(packet)
	return err
}

func (s *rsba1Session) sendTracked(packet []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if len(packet) < 16 {
		return errors.New("invalid RS-BA1 packet")
	}
	seq := s.seq
	packet[6], packet[7] = byte(seq), byte(seq>>8)
	s.history[seq] = append([]byte(nil), packet...)
	// Keep a bounded retransmit window. The protocol sequence is 16-bit.
	if len(s.history) > 256 {
		delete(s.history, seq-256)
	}
	if err := s.sendRaw(packet); err != nil {
		return err
	}
	if !bytes.Equal(packet[:6], []byte{0x10, 0, 0, 0, 0, 0}) {
		s.lastTrackedAt = time.Now()
		select {
		case s.activity <- struct{}{}:
		default:
		}
	}
	s.seq++
	return nil
}

func (s *rsba1Session) sessionPacket(kind byte, seq uint16) []byte {
	return []byte{0x10, 0x00, 0x00, 0x00, kind, 0x00, byte(seq), byte(seq >> 8),
		byte(s.localSID >> 24), byte(s.localSID >> 16), byte(s.localSID >> 8), byte(s.localSID),
		byte(s.remoteSID >> 24), byte(s.remoteSID >> 16), byte(s.remoteSID >> 8), byte(s.remoteSID)}
}

func (s *rsba1Session) sendSessionPacket(kind byte, seq uint16) error {
	p := s.sessionPacket(kind, seq)
	if err := s.sendRaw(p); err != nil {
		return err
	}
	return s.sendRaw(p)
}

func (s *rsba1Session) readPacket(timeout time.Duration) ([]byte, error) {
	if err := s.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	defer s.conn.SetReadDeadline(time.Time{})
	buf := make([]byte, 1500)
	n, err := s.conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), buf[:n]...), nil
}

func (s *rsba1Session) handshake(ctx context.Context) error {
	if err := s.sendSessionPacket(0x03, 0); err != nil {
		return err
	}
	deadline := time.Now().Add(rsba1ConnectTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	for time.Now().Before(deadline) {
		p, err := s.readPacket(time.Until(deadline))
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				break
			}
			return err
		}
		if len(p) == 16 && bytes.Equal(p[:8], []byte{0x10, 0, 0, 0, 0x04, 0, 0, 0}) {
			s.remoteSID = binary.BigEndian.Uint32(p[8:12])
			s.gotRemoteSID = true
			break
		}
	}
	if s.remoteSID == 0 {
		return errors.New("RS-BA1 UDP handshake timed out waiting for packet 4")
	}
	if err := s.sendSessionPacket(0x06, 1); err != nil {
		return err
	}
	deadline = time.Now().Add(rsba1ConnectTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	for time.Now().Before(deadline) {
		p, err := s.readPacket(time.Until(deadline))
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				break
			}
			return err
		}
		if len(p) == 16 && bytes.Equal(p[:8], []byte{0x10, 0, 0, 0, 0x06, 0, 1, 0}) {
			return nil
		}
	}
	return errors.New("RS-BA1 UDP handshake timed out waiting for packet 6")
}

func passcode(value string) [16]byte {
	// The 95-byte substitution table is part of the RS-BA1 protocol's
	// reverse-engineered password obfuscation used by the reference client.
	var out [16]byte
	for i := 0; i < len(value) && i < len(out); i++ {
		v := int(value[i]) + i
		if v > 126 {
			v = 32 + v%127
		}
		out[i] = rsba1PasscodeTable[byte(v)]
	}
	return out
}

var rsba1PasscodeTable = func() map[byte]byte {
	// The table is initialized from the printable ASCII translation used by
	// kappanhang. Entries omitted from the map translate to NUL.
	pairs := [][2]byte{
		{32, 0x47}, {33, 0x5d}, {34, 0x4c}, {35, 0x42}, {36, 0x66}, {37, 0x20}, {38, 0x23}, {39, 0x46}, {40, 0x4e}, {41, 0x57}, {42, 0x45}, {43, 0x3d}, {44, 0x67}, {45, 0x76}, {46, 0x60}, {47, 0x41},
		{48, 0x62}, {49, 0x39}, {50, 0x59}, {51, 0x2d}, {52, 0x68}, {53, 0x7e}, {54, 0x7c}, {55, 0x65}, {56, 0x7d}, {57, 0x49}, {58, 0x29}, {59, 0x72}, {60, 0x73}, {61, 0x78}, {62, 0x21}, {63, 0x6e},
		{64, 0x5a}, {65, 0x5e}, {66, 0x4a}, {67, 0x3e}, {68, 0x71}, {69, 0x2c}, {70, 0x2a}, {71, 0x54}, {72, 0x3c}, {73, 0x3a}, {74, 0x63}, {75, 0x4f}, {76, 0x43}, {77, 0x75}, {78, 0x27}, {79, 0x79},
		{80, 0x5b}, {81, 0x35}, {82, 0x70}, {83, 0x48}, {84, 0x6b}, {85, 0x56}, {86, 0x6f}, {87, 0x34}, {88, 0x32}, {89, 0x6c}, {90, 0x30}, {91, 0x61}, {92, 0x6d}, {93, 0x7b}, {94, 0x2f}, {95, 0x4b},
		{96, 0x64}, {97, 0x38}, {98, 0x2b}, {99, 0x2e}, {100, 0x50}, {101, 0x40}, {102, 0x3f}, {103, 0x55}, {104, 0x33}, {105, 0x37}, {106, 0x25}, {107, 0x77}, {108, 0x24}, {109, 0x26}, {110, 0x74}, {111, 0x6a},
		{112, 0x28}, {113, 0x53}, {114, 0x4d}, {115, 0x69}, {116, 0x22}, {117, 0x5c}, {118, 0x44}, {119, 0x31}, {120, 0x36}, {121, 0x58}, {122, 0x3b}, {123, 0x7a}, {124, 0x51}, {125, 0x5f}, {126, 0x52},
	}
	t := make(map[byte]byte, len(pairs))
	for _, p := range pairs {
		t[p[0]] = p[1]
	}
	return t
}()

func (s *rsba1Session) sendLogin(username, password string) error {
	var random [2]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	u, p := passcode(username), passcode(password)
	packet := make([]byte, 128)
	packet[0] = 0x80
	binary.BigEndian.PutUint32(packet[8:12], s.localSID)
	binary.BigEndian.PutUint32(packet[12:16], s.remoteSID)
	packet[19], packet[20] = 0x70, 0x01
	binary.LittleEndian.PutUint16(packet[23:25], s.authSeq)
	s.authSeq++
	packet[26], packet[27] = random[0], random[1]
	copy(packet[64:80], u[:])
	copy(packet[80:96], p[:])
	copy(packet[96:104], []byte("icom-pc\x00"))
	return s.sendTracked(packet)
}

func (s *rsba1Session) sendAuth(magic byte, authID [6]byte) error {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	packet := make([]byte, 64)
	packet[0] = 0x40
	binary.BigEndian.PutUint32(packet[8:12], s.localSID)
	binary.BigEndian.PutUint32(packet[12:16], s.remoteSID)
	packet[19], packet[20], packet[21] = 0x30, 0x01, magic
	binary.LittleEndian.PutUint16(packet[23:25], s.authSeq)
	copy(packet[26:32], authID[:])
	s.authSeq++
	return s.sendTracked(packet)
}

func (s *rsba1Session) sendKeepalive() error {
	packet := []byte{0x15, 0, 0, 0, 0x07, 0, 0, 0,
		byte(s.localSID >> 24), byte(s.localSID >> 16), byte(s.localSID >> 8), byte(s.localSID),
		byte(s.remoteSID >> 24), byte(s.remoteSID >> 16), byte(s.remoteSID >> 8), byte(s.remoteSID),
		0x00, 0, 0, 0, 0}
	var id [1]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	packet[6], packet[7] = byte(s.pingSeq), byte(s.pingSeq>>8)
	packet[17] = id[0]
	binary.LittleEndian.PutUint16(packet[18:20], s.pingInnerSeq)
	packet[20] = 0x06
	s.pingSeq++
	s.pingInnerSeq++
	return s.sendRaw(packet)
}

func (s *rsba1Session) sendPingReply(request []byte) error {
	if len(request) != 21 {
		return nil
	}
	packet := []byte{0x15, 0, 0, 0, 0x07, 0, request[6], request[7],
		byte(s.localSID >> 24), byte(s.localSID >> 16), byte(s.localSID >> 8), byte(s.localSID),
		byte(s.remoteSID >> 24), byte(s.remoteSID >> 16), byte(s.remoteSID >> 8), byte(s.remoteSID),
		0x01, request[17], request[18], request[19], request[20]}
	return s.sendRaw(packet)
}

func (s *rsba1Session) sendIdle() error {
	return s.sendTracked(s.sessionPacket(0x00, 0))
}

func (s *rsba1Session) resend(seq uint16) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	p := s.history[seq]
	if p == nil {
		return nil
	}
	if err := s.sendRaw(p); err != nil {
		return err
	}
	return s.sendRaw(p)
}

func (s *rsba1Session) handleRetransmit(p []byte) {
	if len(p) < 16 {
		return
	}
	if bytes.Equal(p[:6], []byte{0x10, 0, 0, 0, 1, 0}) {
		_ = s.resend(binary.LittleEndian.Uint16(p[6:8]))
		return
	}
	if bytes.Equal(p[:6], []byte{0x18, 0, 0, 0, 1, 0}) {
		for i := 16; i+3 < len(p); i += 4 {
			start := binary.LittleEndian.Uint16(p[i : i+2])
			end := binary.LittleEndian.Uint16(p[i+2 : i+4])
			for seq := start; ; seq++ {
				_ = s.resend(seq)
				if seq == end {
					break
				}
			}
		}
	}
}

func isUDPPing(p []byte) bool {
	return len(p) == 21 && p[1] == 0 && p[2] == 0 && p[3] == 0 && p[4] == 0x07 && p[5] == 0
}

func (s *rsba1Session) reportFailure(err error) {
	s.failed.Store(true)
	select {
	case s.errors <- err:
	default:
	}
}

func (s *rsba1Session) run(onPacket func([]byte), useIdle bool) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ping := time.NewTicker(rsba1PingInterval)
		defer ping.Stop()
		var idle *time.Timer
		var idleC <-chan time.Time
		if useIdle {
			interval := rsba1IdleInterval
			s.writeMu.Lock()
			if time.Since(s.lastTrackedAt) < time.Second {
				interval = rsba1ReadPoll
			}
			s.writeMu.Unlock()
			idle = time.NewTimer(interval)
			idleC = idle.C
			defer idle.Stop()
		}
		for {
			select {
			case <-s.done:
				return
			default:
			}
			_ = s.conn.SetReadDeadline(time.Now().Add(rsba1ReadPoll))
			buf := make([]byte, 1500)
			n, err := s.conn.Read(buf)
			if err == nil && n > 0 {
				p := append([]byte(nil), buf[:n]...)
				if isUDPPing(p) {
					if p[16] == 0 {
						_ = s.sendPingReply(p)
					}
				} else if len(p) >= 16 && (bytes.Equal(p[:6], []byte{0x10, 0, 0, 0, 1, 0}) || bytes.Equal(p[:6], []byte{0x18, 0, 0, 0, 1, 0})) {
					s.handleRetransmit(p)
				} else if onPacket != nil {
					onPacket(p)
				}
			} else if err != nil {
				if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
					s.reportFailure(err)
					return
				}
			}
			select {
			case <-s.done:
				return
			case <-ping.C:
				if err := s.sendKeepalive(); err != nil {
					s.reportFailure(err)
					return
				}
			case <-s.activity:
				if idle != nil {
					if !idle.Stop() {
						select {
						case <-idle.C:
						default:
						}
					}
					idle.Reset(rsba1ReadPoll)
				}
			case <-idleC:
				if err := s.sendIdle(); err != nil {
					s.reportFailure(err)
					return
				}
				s.writeMu.Lock()
				active := time.Since(s.lastTrackedAt) < time.Second
				s.writeMu.Unlock()
				interval := rsba1IdleInterval
				if active {
					interval = rsba1ReadPoll
				}
				idle.Reset(interval)
			default:
			}
		}
	}()
}

func (s *rsba1Session) closeSession() {
	if s == nil {
		return
	}
	s.close.Do(func() {
		close(s.done)
		if s.conn != nil {
			_ = s.conn.SetDeadline(time.Now().Add(100 * time.Millisecond))
			if s.gotRemoteSID {
				_ = s.sendSessionPacket(0x05, 0)
			}
			_ = s.conn.Close()
		}
	})
	s.wg.Wait()
}

func (s *rsba1Session) buildCIVPacket(frame []byte) ([]byte, error) {
	if len(frame) == 0 || len(frame) > rsba1MaxCIVLength {
		return nil, fmt.Errorf("CI-V frame length must be 1..%d bytes", rsba1MaxCIVLength)
	}
	l := byte(len(frame))
	packet := []byte{0x15 + l, 0, 0, 0, 0, 0, 0, 0,
		byte(s.localSID >> 24), byte(s.localSID >> 16), byte(s.localSID >> 8), byte(s.localSID),
		byte(s.remoteSID >> 24), byte(s.remoteSID >> 16), byte(s.remoteSID >> 8), byte(s.remoteSID),
		0xC1, l, 0, byte(s.civSeq >> 8), byte(s.civSeq)}
	packet = append(packet, frame...)
	return packet, nil
}

func (s *rsba1Session) sendCIV(frame []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if len(frame) == 0 || len(frame) > rsba1MaxCIVLength {
		return fmt.Errorf("CI-V frame length must be 1..%d bytes", rsba1MaxCIVLength)
	}
	l := byte(len(frame))
	seq := s.seq
	packet := []byte{0x15 + l, 0, 0, 0, 0, 0, byte(seq), byte(seq >> 8),
		byte(s.localSID >> 24), byte(s.localSID >> 16), byte(s.localSID >> 8), byte(s.localSID),
		byte(s.remoteSID >> 24), byte(s.remoteSID >> 16), byte(s.remoteSID >> 8), byte(s.remoteSID),
		0xC1, l, 0, byte(s.civSeq >> 8), byte(s.civSeq)}
	packet = append(packet, frame...)
	s.history[seq] = append([]byte(nil), packet...)
	if len(s.history) > 256 {
		delete(s.history, seq-256)
	}
	if err := s.sendRaw(packet); err != nil {
		return err
	}
	s.lastTrackedAt = time.Now()
	select {
	case s.activity <- struct{}{}:
	default:
	}
	s.seq++
	s.civSeq++
	return nil
}

func (s *rsba1Session) sendOpenClose(closeChannel bool) error {
	magic := byte(0x05)
	if closeChannel {
		magic = 0x00
	}
	p := []byte{0x16, 0, 0, 0, 0, 0, 0, 0,
		byte(s.localSID >> 24), byte(s.localSID >> 16), byte(s.localSID >> 8), byte(s.localSID),
		byte(s.remoteSID >> 24), byte(s.remoteSID >> 16), byte(s.remoteSID >> 8), byte(s.remoteSID),
		0xC0, 0x01, 0, byte(s.civSeq >> 8), byte(s.civSeq), magic}
	if err := s.sendTracked(p); err != nil {
		return err
	}
	s.civSeq++
	return nil
}

func parseRSBA1SerialData(p []byte) ([]byte, bool) {
	if len(p) < 22 || p[16] != 0xC1 {
		return nil, false
	}
	l := int(p[17])
	if l == 0 || l > rsba1MaxCIVLength || len(p) < 21+l || int(p[0]) != 0x15+l {
		return nil, false
	}
	return append([]byte(nil), p[21:21+l]...), true
}

func (r *RSBA1Client) Connect(ctx context.Context, host, username, password string, controlPort, serialPort int) error {
	host = strings.TrimSpace(host)
	username = strings.TrimSpace(username)
	if host == "" {
		return errors.New("IC-705 Wi-Fi address is empty")
	}
	if username == "" || password == "" {
		return errors.New("RS-BA1 username and password are required")
	}
	if controlPort == 0 {
		controlPort = DefaultRSBA1ControlPort
	}
	if serialPort == 0 {
		serialPort = DefaultRSBA1SerialPort
	}
	if serialPort < 1 || serialPort > 65535 {
		return fmt.Errorf("invalid RS-BA1 serial UDP port: %d", serialPort)
	}

	control, err := newRSBA1Session(host, controlPort)
	if err != nil {
		return err
	}
	cleanup := func() { control.closeSession() }
	if err := control.handshake(ctx); err != nil {
		cleanup()
		return fmt.Errorf("RS-BA1 control handshake: %w", err)
	}
	control.seq = 1
	control.pingSeq = 2
	control.pingInnerSeq = 0x8304
	if err := control.sendLogin(username, password); err != nil {
		cleanup()
		return fmt.Errorf("RS-BA1 login: %w", err)
	}
	login, err := waitRSBA1Packet(control, rsba1AuthTimeout, false, func(p []byte) bool {
		return len(p) == 96 && p[0] == 0x60
	})
	if err != nil {
		cleanup()
		return fmt.Errorf("RS-BA1 login response: %w", err)
	}
	if len(login) != 96 || login[0] != 0x60 {
		cleanup()
		return fmt.Errorf("unexpected RS-BA1 login response (length=%d, type=%02X)", len(login), firstByte(login))
	}
	if bytes.Equal(login[48:52], []byte{0xFF, 0xFF, 0xFF, 0xFE}) {
		cleanup()
		return errors.New("RS-BA1 rejected username/password; check IC-705 Remote settings")
	}
	var authID [6]byte
	copy(authID[:], login[26:32])

	// The radio advertises capabilities while the two-stage authentication
	// exchange is active. Both replies may arrive in either order.
	if err := control.sendAuth(0x02, authID); err != nil {
		cleanup()
		return err
	}
	if err := control.sendAuth(0x05, authID); err != nil {
		cleanup()
		return err
	}
	var replyID [16]byte
	gotReply, gotAuth := false, false
	deadline := time.Now().Add(rsba1AuthTimeout)
	pingTicker := time.NewTicker(rsba1PingInterval)
	defer pingTicker.Stop()
	idleTimer := time.NewTimer(rsba1ReadPoll)
	defer idleTimer.Stop()
	for time.Now().Before(deadline) && (!gotReply || !gotAuth) {
		p, err := readRSBA1Maintained(control, deadline, pingTicker, idleTimer)
		if err != nil {
			cleanup()
			return err
		}
		if len(p) == 0 {
			continue
		}
		switch {
		case len(p) == 168 && bytes.Equal(p[:6], []byte{0xA8, 0, 0, 0, 0, 0}):
			copy(replyID[:], p[66:82])
			gotReply = true
		case len(p) == 64 && bytes.Equal(p[:6], []byte{0x40, 0, 0, 0, 0, 0}) && p[21] == 0x05:
			gotAuth = true
		case len(p) == 80 && bytes.Equal(p[:6], []byte{0x50, 0, 0, 0, 0, 0}) && bytes.Equal(p[48:51], []byte{0xFF, 0xFF, 0xFF}):
			cleanup()
			return errors.New("RS-BA1 authentication failed; the IC-705 may already be connected to another remote client")
		}
	}
	if !gotAuth || !gotReply {
		cleanup()
		return errors.New("RS-BA1 authentication timed out; check Network Control and credentials")
	}

	if err := control.sendSerialAndAudioRequest(username, authID, replyID, serialPort); err != nil {
		cleanup()
		return err
	}
	grant, err := waitRSBA1Packet(control, rsba1AuthTimeout, true, func(p []byte) bool {
		return len(p) == 144 && p[0] == 0x90
	})
	if err != nil {
		cleanup()
		return fmt.Errorf("RS-BA1 CI-V stream request: %w", err)
	}
	if grant[96] != 1 {
		cleanup()
		return fmt.Errorf("IC-705 did not grant the CI-V stream (status %02X)", grant[96])
	}
	copy(authID[:], grant[26:32])
	// The response updates the control-channel session identifiers used for
	// future reauthentication and clean shutdown.
	control.remoteSID = binary.BigEndian.Uint32(grant[8:12])
	control.localSID = binary.BigEndian.Uint32(grant[12:16])
	control.gotRemoteSID = true
	control.run(nil, true)

	serial, err := newRSBA1Session(host, serialPort)
	if err != nil {
		cleanup()
		return err
	}
	if err := serial.handshake(ctx); err != nil {
		serial.closeSession()
		cleanup()
		return fmt.Errorf("RS-BA1 serial handshake: %w", err)
	}
	serial.seq = 1
	serial.pingSeq = 1
	serial.pingInnerSeq = 0x8304
	if err := serial.sendOpenClose(false); err != nil {
		serial.closeSession()
		cleanup()
		return fmt.Errorf("open CI-V data channel: %w", err)
	}

	// RS-BA1 grants serial and audio streams together. Establish and maintain
	// the audio UDP session for protocol compatibility, while discarding its
	// payload because this application only exposes CI-V control.
	audio, err := newRSBA1Session(host, DefaultRSBA1AudioPort)
	if err != nil {
		serial.closeSession()
		cleanup()
		return err
	}
	if err := audio.handshake(ctx); err != nil {
		audio.closeSession()
		serial.closeSession()
		cleanup()
		return fmt.Errorf("RS-BA1 audio session handshake: %w", err)
	}
	audio.seq = 1
	audio.pingSeq = 1
	audio.pingInnerSeq = 0x8304

	r.host, r.controlPort, r.serialPort = host, controlPort, serialPort
	r.username, r.password = username, password
	r.control, r.serial, r.audio = control, serial, audio
	r.authID = authID
	r.closed = false
	r.reauthStop = make(chan struct{})
	serial.run(func(p []byte) {
		if civFrame, ok := parseRSBA1SerialData(p); ok {
			select {
			case serial.frames <- civFrame:
			default:
				select {
				case <-serial.frames:
				default:
				}
				select {
				case serial.frames <- civFrame:
				default:
				}
			}
		}
	}, true)
	audio.run(nil, false)
	r.reauthWG.Add(1)
	go func() {
		defer r.reauthWG.Done()
		ticker := time.NewTicker(rsba1ReauthInterval)
		defer ticker.Stop()
		for {
			select {
			case <-r.reauthStop:
				return
			case <-ticker.C:
				if err := control.sendAuth(0x05, authID); err != nil {
					select {
					case control.errors <- err:
					default:
					}
					return
				}
			}
		}
	}()
	return nil
}

func firstByte(p []byte) byte {
	if len(p) == 0 {
		return 0
	}
	return p[0]
}

func waitRSBA1Packet(s *rsba1Session, timeout time.Duration, maintain bool, match func([]byte) bool) ([]byte, error) {
	deadline := time.Now().Add(timeout)
	var pingTicker *time.Ticker
	var idleTimer *time.Timer
	if maintain {
		pingTicker = time.NewTicker(rsba1PingInterval)
		defer pingTicker.Stop()
		idleTimer = time.NewTimer(rsba1ReadPoll)
		defer idleTimer.Stop()
	}
	for time.Now().Before(deadline) {
		var p []byte
		var err error
		if maintain {
			p, err = readRSBA1Maintained(s, deadline, pingTicker, idleTimer)
		} else {
			p, err = s.readPacket(time.Until(deadline))
		}
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() && time.Now().Before(deadline) {
				continue
			}
			return nil, err
		}
		if len(p) == 0 {
			continue
		}
		if isUDPPing(p) {
			if p[16] == 0 {
				_ = s.sendPingReply(p)
			}
			continue
		}
		if len(p) >= 16 && (bytes.Equal(p[:6], []byte{0x10, 0, 0, 0, 1, 0}) || bytes.Equal(p[:6], []byte{0x18, 0, 0, 0, 1, 0})) {
			s.handleRetransmit(p)
			continue
		}
		if match(p) {
			return p, nil
		}
	}
	return nil, errors.New("timed out")
}

// readRSBA1Maintained keeps the control/serial session alive while the caller
// performs synchronous handshake reads on that same UDP socket.
func readRSBA1Maintained(s *rsba1Session, deadline time.Time, pingTicker *time.Ticker, idleTimer *time.Timer) ([]byte, error) {
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return nil, context.DeadlineExceeded
	}
	readFor := rsba1ReadPoll
	if remaining < readFor {
		readFor = remaining
	}
	p, err := s.readPacket(readFor)
	if err != nil {
		if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
			return nil, err
		}
	} else if len(p) > 0 {
		if isUDPPing(p) {
			if p[16] == 0 {
				_ = s.sendPingReply(p)
			}
			p = nil
		} else if len(p) >= 16 && (bytes.Equal(p[:6], []byte{0x10, 0, 0, 0, 1, 0}) || bytes.Equal(p[:6], []byte{0x18, 0, 0, 0, 1, 0})) {
			s.handleRetransmit(p)
			p = nil
		}
	}
	select {
	case <-pingTicker.C:
		if err := s.sendKeepalive(); err != nil {
			return nil, err
		}
	default:
	}
	select {
	case <-idleTimer.C:
		if err := s.sendIdle(); err != nil {
			return nil, err
		}
		s.writeMu.Lock()
		active := time.Since(s.lastTrackedAt) < time.Second
		s.writeMu.Unlock()
		interval := rsba1IdleInterval
		if active {
			interval = rsba1ReadPoll
		}
		idleTimer.Reset(interval)
	default:
	}
	return p, nil
}

func (s *rsba1Session) sendSerialAndAudioRequest(username string, authID [6]byte, replyID [16]byte, serialPort int) error {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	u := passcode(username)
	p := make([]byte, 144)
	p[0] = 0x90
	binary.BigEndian.PutUint32(p[8:12], s.localSID)
	binary.BigEndian.PutUint32(p[12:16], s.remoteSID)
	p[19], p[20], p[21] = 0x80, 0x01, 0x03
	binary.LittleEndian.PutUint16(p[23:25], s.authSeq)
	s.authSeq++
	copy(p[26:32], authID[:])
	copy(p[32:48], replyID[:])
	copy(p[64:72], []byte("IC-705\x00\x00"))
	copy(p[96:112], u[:])
	copy(p[112:144], []byte{
		0x01, 0x01, 0x04, 0x04, 0x00, 0x00, 0xBB, 0x80,
		0x00, 0x00, 0xBB, 0x80,
		0x00, 0x00, byte(serialPort >> 8), byte(serialPort),
		0x00, 0x00, byte(DefaultRSBA1AudioPort >> 8), byte(DefaultRSBA1AudioPort & 0xff),
		0x00, 0x00, 0x01, 0x2C, 0x01, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
	})
	return s.sendTracked(p)
}

func (r *RSBA1Client) SendCIV(ctx context.Context, frame []byte, wantRead bool, radioAddress byte, command ...byte) ([]byte, error) {
	r.mu.Lock()
	serial, control, audio := r.serial, r.control, r.audio
	closed := r.closed
	r.mu.Unlock()
	if serial == nil || control == nil || audio == nil || closed || serial.failed.Load() || control.failed.Load() || audio.failed.Load() {
		return nil, errors.New("IC-705 Wi-Fi session is disconnected")
	}
	if err := serial.sendCIV(frame); err != nil {
		return nil, fmt.Errorf("send CI-V over RS-BA1: %w", err)
	}
	deadline := time.NewTimer(900 * time.Millisecond)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case err := <-serial.errors:
			return nil, fmt.Errorf("RS-BA1 serial stream: %w", err)
		case err := <-control.errors:
			return nil, fmt.Errorf("RS-BA1 control stream: %w", err)
		case err := <-audio.errors:
			return nil, fmt.Errorf("RS-BA1 audio session: %w", err)
		case frame := <-serial.frames:
			if wantRead {
				if isResponseForAddress(frame, radioAddress, command...) || isNGForAddress(frame, radioAddress) {
					return frame, nil
				}
			} else if isACKForAddress(frame, radioAddress) || isNGForAddress(frame, radioAddress) {
				return frame, nil
			}
		case <-deadline.C:
			return nil, errors.New("RS-BA1 CI-V response timeout; check WLAN signal and radio Network Control")
		}
	}
}

func (r *RSBA1Client) IsConnected() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.closed && r.serial != nil && r.control != nil && r.audio != nil &&
		!r.serial.failed.Load() && !r.control.failed.Load() && !r.audio.failed.Load()
}

func (r *RSBA1Client) Address() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.host == "" {
		return ""
	}
	return net.JoinHostPort(r.host, strconv.Itoa(r.controlPort))
}

func (r *RSBA1Client) Disconnect() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	control, serial, audio, authID, reauthStop := r.control, r.serial, r.audio, r.authID, r.reauthStop
	r.control, r.serial, r.audio = nil, nil, nil
	r.authID = [6]byte{}
	r.reauthStop = nil
	r.mu.Unlock()
	if reauthStop != nil {
		close(reauthStop)
	}
	r.reauthWG.Wait()
	if control != nil {
		_ = control.sendAuth(0x01, authID)
	}
	if serial != nil {
		_ = serial.sendOpenClose(true)
		serial.closeSession()
	}
	if audio != nil {
		audio.closeSession()
	}
	if control != nil {
		control.closeSession()
	}
	return nil
}
