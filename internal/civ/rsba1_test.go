package civ

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

func TestRSBA1CIVDatagramEncapsulationAndDecapsulation(t *testing.T) {
	frame := []byte{0xFE, 0xFE, 0xA4, 0xE0, 0x1A, 0x05, 0x01, 0x18, 0xFD}
	s := &rsba1Session{localSID: 0x11223344, remoteSID: 0x55667788, civSeq: 0x1234}
	packet, err := s.buildCIVPacket(frame)
	if err != nil {
		t.Fatal(err)
	}
	if len(packet) != 21+len(frame) || int(packet[0]) != 0x15+len(frame) {
		t.Fatalf("unexpected RS-BA1 packet length/header: % X", packet[:minInt(len(packet), 22)])
	}
	if binary.BigEndian.Uint32(packet[8:12]) != s.localSID || binary.BigEndian.Uint32(packet[12:16]) != s.remoteSID {
		t.Fatalf("session IDs were not encoded in network byte order: % X", packet[8:16])
	}
	if packet[16] != 0xC1 || int(packet[17]) != len(frame) ||
		binary.BigEndian.Uint16(packet[19:21]) != 0x1234 || !bytes.Equal(packet[21:], frame) {
		t.Fatalf("CI-V payload was not encapsulated correctly: % X", packet)
	}
	decoded, ok := parseRSBA1SerialData(packet)
	if !ok || !bytes.Equal(decoded, frame) {
		t.Fatalf("CI-V payload did not decode: % X, %v", decoded, ok)
	}
}

func TestRSBA1RejectsMalformedSerialDatagrams(t *testing.T) {
	valid := []byte{0x1B, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 2, 0xC1, 6, 0, 0, 1, 0xFE, 0xFE, 0xE0, 0xA4, 0xFB, 0xFD}
	if _, ok := parseRSBA1SerialData(valid); !ok {
		t.Fatal("valid serial data packet was rejected")
	}
	for _, packet := range [][]byte{
		valid[:20],
		append([]byte(nil), valid[:len(valid)-1]...),
		append([]byte(nil), valid...),
	} {
		if len(packet) > 16 && packet[16] == 0xC1 && len(packet) > 17 {
			packet[17] = 0xFF
		}
		if _, ok := parseRSBA1SerialData(packet); ok {
			t.Fatalf("malformed packet accepted: % X", packet)
		}
	}
}

func TestRSBA1AuthenticationAndStreamRequestPackets(t *testing.T) {
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := net.DialUDP("udp4", nil, server.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	s := &rsba1Session{
		conn: client, localSID: 0x11223344, remoteSID: 0x55667788,
		seq: 1, history: make(map[uint16][]byte), activity: make(chan struct{}, 1),
	}
	read := func() []byte {
		t.Helper()
		_ = server.SetReadDeadline(time.Now().Add(time.Second))
		buf := make([]byte, 512)
		n, _, err := server.ReadFromUDP(buf)
		if err != nil {
			t.Fatal(err)
		}
		return append([]byte(nil), buf[:n]...)
	}

	if err := s.sendLogin("beer", "beerbeer"); err != nil {
		t.Fatal(err)
	}
	login := read()
	if len(login) != 128 || login[0] != 0x80 || binary.LittleEndian.Uint16(login[23:25]) != 0 ||
		!bytes.Equal(login[96:104], []byte("icom-pc\x00")) {
		t.Fatalf("unexpected RS-BA1 login packet: % X", login)
	}
	if !bytes.Equal(login[64:68], []byte{0x2B, 0x3F, 0x55, 0x5C}) {
		t.Fatalf("unexpected RS-BA1 username encoding: % X", login[64:80])
	}

	authID := [6]byte{1, 2, 3, 4, 5, 6}
	if err := s.sendAuth(0x02, authID); err != nil {
		t.Fatal(err)
	}
	auth1 := read()
	if len(auth1) != 64 || auth1[21] != 0x02 || binary.LittleEndian.Uint16(auth1[23:25]) != 1 ||
		!bytes.Equal(auth1[26:32], authID[:]) {
		t.Fatalf("unexpected RS-BA1 first auth packet: % X", auth1)
	}
	if err := s.sendAuth(0x05, authID); err != nil {
		t.Fatal(err)
	}
	auth2 := read()
	if auth2[21] != 0x05 || binary.LittleEndian.Uint16(auth2[23:25]) != 2 {
		t.Fatalf("unexpected RS-BA1 second auth packet: % X", auth2)
	}

	var replyID [16]byte
	for i := range replyID {
		replyID[i] = byte(i + 10)
	}
	if err := s.sendSerialAndAudioRequest("beer", authID, replyID, DefaultRSBA1SerialPort); err != nil {
		t.Fatal(err)
	}
	request := read()
	if len(request) != 144 || request[0] != 0x90 || request[21] != 0x03 ||
		binary.LittleEndian.Uint16(request[23:25]) != 3 ||
		!bytes.Equal(request[26:32], authID[:]) || !bytes.Equal(request[32:48], replyID[:]) {
		t.Fatalf("unexpected RS-BA1 serial/audio request: % X", request)
	}
	if !bytes.Equal(request[112:136], []byte{
		0x01, 0x01, 0x04, 0x04, 0x00, 0x00, 0xBB, 0x80,
		0x00, 0x00, 0xBB, 0x80,
		0x00, 0x00, 0xC3, 0x52,
		0x00, 0x00, 0xC3, 0x53,
		0x00, 0x00, 0x01, 0x2C,
	}) {
		t.Fatalf("unexpected RS-BA1 stream capabilities/ports: % X", request[112:136])
	}
}

func TestRSBA1SendCIVTracksAndIncrementsSequence(t *testing.T) {
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := net.DialUDP("udp4", nil, server.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	s := &rsba1Session{
		conn: client, localSID: 0x01020304, remoteSID: 0x05060708,
		seq: 7, civSeq: 9, history: make(map[uint16][]byte), activity: make(chan struct{}, 1),
	}
	frame := []byte{0xFE, 0xFE, 0xA4, 0xE0, 0x03, 0xFD}
	if err := s.sendCIV(frame); err != nil {
		t.Fatal(err)
	}
	_ = server.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 128)
	n, _, err := server.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	packet := buf[:n]
	if packet[6] != 7 || packet[7] != 0 || binary.BigEndian.Uint16(packet[19:21]) != 9 ||
		!bytes.Equal(packet[21:], frame) || s.seq != 8 || s.civSeq != 10 {
		t.Fatalf("unexpected outgoing RS-BA1 CI-V packet/state: % X, seq=%d civSeq=%d", packet, s.seq, s.civSeq)
	}
}

func TestRSBA1PasscodeEncoding(t *testing.T) {
	got := passcode("beer")
	want := [16]byte{0x2B, 0x3F, 0x55, 0x5C}
	if got != want {
		t.Fatalf("passcode(beer) = % X, want prefix % X", got, want[:4])
	}
}

func TestIC705SkyCATUsesRawCIVTCPFrames(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	serverErr := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		defer conn.Close()
		readFrame := func() ([]byte, error) {
			var frame []byte
			for len(frame) < 128 {
				b := make([]byte, 1)
				n, err := conn.Read(b)
				if err != nil {
					return nil, err
				}
				if n == 1 {
					frame = append(frame, b[0])
					if b[0] == 0xFD {
						return frame, nil
					}
				}
			}
			return nil, net.ErrClosed
		}

		request, err := readFrame()
		if err != nil {
			serverErr <- err
			return
		}
		wantRead := []byte{0xFE, 0xFE, 0xA4, 0xE0, 0x1A, 0x05, 0x01, 0x18, 0xFD}
		if !bytes.Equal(request, wantRead) {
			serverErr <- errUnexpectedFrame{got: request, want: wantRead}
			return
		}
		if _, err := conn.Write([]byte{0xFE, 0xFE, 0xE0, 0xA4, 0x1A, 0x05, 0x01, 0x18, 0x03, 0xFD}); err != nil {
			serverErr <- err
			return
		}
		request, err = readFrame()
		if err != nil {
			serverErr <- err
			return
		}
		wantWrite := []byte{0xFE, 0xFE, 0xA4, 0xE0, 0x1A, 0x05, 0x01, 0x18, 0x00, 0xFD}
		if !bytes.Equal(request, wantWrite) {
			serverErr <- errUnexpectedFrame{got: request, want: wantWrite}
			return
		}
		_, err = conn.Write([]byte{0xFE, 0xFE, 0xE0, 0xA4, 0xFB, 0xFD})
		serverErr <- err
	}()

	client := NewClient()
	if err := client.SetModel(ModelIC705); err != nil {
		t.Fatal(err)
	}
	if err := client.ConnectSkyCAT(listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	value, err := client.GetDataOffModInput(context.Background())
	if err != nil || value != ModWLAN {
		t.Fatalf("IC-705 raw SkyCAT read: value=%v err=%v", value, err)
	}
	if err := client.SetDataOffModInput(context.Background(), ModMIC); err != nil {
		t.Fatal(err)
	}
	if err := client.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
	tx, rx := client.LastFrames()
	if tx != "FE FE A4 E0 1A 05 01 18 00 FD" || rx != "FE FE E0 A4 FB FD" {
		t.Fatalf("last CI-V frames not retained: TX=%q RX=%q", tx, rx)
	}
}

type errUnexpectedFrame struct {
	got  []byte
	want []byte
}

func (e errUnexpectedFrame) Error() string {
	return "unexpected CI-V frame: got " + FormatFrame(e.got) + ", want " + FormatFrame(e.want)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
