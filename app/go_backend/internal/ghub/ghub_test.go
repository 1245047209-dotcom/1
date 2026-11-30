package ghub

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestReadConstrainedLocalProtocol(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- serveFixture(server) }()
	got, err := read(ctx, client, []string{`\\?\USB#selected`}, false)
	client.Close()
	if err != nil || got.Level != 82 || got.Status != "电池供电" || got.RemainingHours == nil || *got.RemainingHours != 26 {
		t.Fatalf("battery reading failed: %+v %v", got, err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func serveFixture(conn net.Conn) error {
	reader := bufio.NewReader(conn)
	request, err := http.ReadRequest(reader)
	if err != nil {
		return err
	}
	if request.Method != "GET" || request.URL.Path != "/" || request.Host != loopback || request.Header.Get("Origin") != "file://" ||
		request.Header.Get("Sec-WebSocket-Protocol") != "json" {
		return fmt.Errorf("unexpected handshake: %v", request)
	}
	digest := sha1.Sum([]byte(request.Header.Get("Sec-WebSocket-Key") + websocketGUID))
	if _, err := fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\nSec-WebSocket-Protocol: json\r\n\r\n", base64.StdEncoding.EncodeToString(digest[:])); err != nil {
		return err
	}
	if err := expectGet(reader, "/devices/list"); err != nil {
		return err
	}
	list := `{"path":"/devices/list","payload":{"deviceInfos":[{"id":"devOther","deviceType":"MOUSE","displayName":"G PRO Wireless Gaming Mouse","path":"usb-other","capabilities":{"hasBatteryStatus":true}},{"id":"devChosen","deviceType":"MOUSE","displayName":"G PRO Wireless Gaming Mouse","path":"\\\\?\\USB#SELECTED:1","capabilities":{"hasBatteryStatus":true}}]}}`
	if err := sendFrameFixture(conn, 1, []byte(list[:len(list)/2])); err != nil {
		return err
	}
	if err := sendFrameFixture(conn, 0x89, []byte("ping")); err != nil {
		return err
	}
	opcode, pong, err := readFixtureFrame(reader)
	if err != nil || opcode != 0x8a || string(pong) != "ping" {
		return fmt.Errorf("invalid pong: %x %q %v", opcode, pong, err)
	}
	if err := sendFrameFixture(conn, 0x80, []byte(list[len(list)/2:])); err != nil {
		return err
	}
	if err := expectGet(reader, "/battery/devChosen/state"); err != nil {
		return err
	}
	return sendFrameFixture(conn, 0x81, []byte(`{"path":"/battery/devChosen/state","payload":{"deviceId":"devChosen","percentage":82.5,"charging":false,"mileage":26,"batteryMileageSupport":"MILEAGE_SUPPORTED"}}`))
}

func expectGet(reader io.Reader, path string) error {
	opcode, data, err := readFixtureFrame(reader)
	if err != nil {
		return err
	}
	var request map[string]string
	if opcode != 0x81 || json.Unmarshal(data, &request) != nil || request["verb"] != "GET" || request["path"] != path {
		return fmt.Errorf("incorrect read request: %x %q", opcode, data)
	}
	return nil
}

func readFixtureFrame(reader io.Reader) (byte, []byte, error) {
	var header [2]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return 0, nil, err
	}
	if header[1]&0x80 == 0 || header[1]&0x7f > 125 {
		return 0, nil, errors.New("fixture expected a small masked client frame")
	}
	var mask [4]byte
	if _, err := io.ReadFull(reader, mask[:]); err != nil {
		return 0, nil, err
	}
	data := make([]byte, header[1]&0x7f)
	if _, err := io.ReadFull(reader, data); err != nil {
		return 0, nil, err
	}
	for i := range data {
		data[i] ^= mask[i%4]
	}
	return header[0], data, nil
}

func sendFrameFixture(conn net.Conn, opcode byte, data []byte) error {
	frame := []byte{opcode}
	if len(data) >= 126 {
		frame = binary.BigEndian.AppendUint16(append(frame, 126), uint16(len(data)))
	} else {
		frame = append(frame, byte(len(data)))
	}
	_, err := conn.Write(append(frame, data...))
	return err
}

func TestReceiverIdentityAmbiguityAndMismatch(t *testing.T) {
	unrelated := device{ID: "devOther", Path: "usb-other"}
	chosen := device{ID: "devChosen", Path: "USB-CHOSEN:1"}
	if got := chooseDevice([]device{unrelated, chosen}, []string{"usb-chosen"}, false); got != chosen.ID {
		t.Fatalf("the exact receiver should select %s, got %s", chosen.ID, got)
	}
	if got := chooseDevice([]device{unrelated}, []string{"usb-chosen"}, true); got != "" {
		t.Fatalf("mismatching physical data fell back to %s", got)
	}
	duplicate := device{ID: "devSecond", Path: "USB-CHOSEN:2"}
	if got := chooseDevice([]device{duplicate, chosen}, []string{"usb-chosen"}, true); got != "" {
		t.Fatalf("ambiguous receivers selected %s", got)
	}
	if got := chooseDevice([]device{{ID: "devNoPhysicalData"}}, []string{"usb-chosen"}, true); got != "devNoPhysicalData" {
		t.Fatalf("singleton without conflicting metadata did not qualify: %s", got)
	}
}

func TestReadIsCancelable(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := read(ctx, client, nil, true); err == nil {
		t.Fatal("timed-out handshake succeeded")
	}
}
