package ghub

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"unicode/utf8"
)

const (
	loopback      = "127.0.0.1:9010"
	maxHeader     = 32 * 1024
	maxMessage    = 2 * 1024 * 1024
	websocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
)

type socket struct {
	conn   net.Conn
	reader *bufio.Reader
}

func upgrade(conn net.Conn) (*socket, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(nonce[:])
	request := "GET / HTTP/1.1\r\nHost: " + loopback + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nOrigin: file://\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: json\r\n\r\n"
	if _, err := io.WriteString(conn, request); err != nil {
		return nil, err
	}
	reader := bufio.NewReaderSize(conn, maxHeader)
	var header bytes.Buffer
	for {
		line, err := reader.ReadSlice('\n')
		if err != nil || header.Len()+len(line) > maxHeader {
			return nil, errors.New("G HUB 握手超时或返回异常")
		}
		header.Write(line)
		if bytes.Equal(line, []byte("\r\n")) {
			break
		}
	}
	response, err := http.ReadResponse(bufio.NewReader(&header), &http.Request{Method: http.MethodGet})
	if err != nil {
		return nil, errors.New("G HUB 本机接口握手失败")
	}
	digest := sha1.Sum([]byte(key + websocketGUID))
	protocol := response.Header.Get("Sec-WebSocket-Protocol")
	if response.StatusCode != http.StatusSwitchingProtocols ||
		!strings.EqualFold(response.Header.Get("Upgrade"), "websocket") ||
		!headerToken(response.Header.Values("Connection"), "upgrade") ||
		response.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(digest[:]) ||
		response.Header.Get("Sec-WebSocket-Extensions") != "" || (protocol != "" && protocol != "json") {
		return nil, errors.New("G HUB 本机接口握手失败")
	}
	return &socket{conn: conn, reader: reader}, nil
}

func headerToken(values []string, token string) bool {
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

func (ws *socket) send(opcode byte, data []byte) error {
	length := len(data)
	if length > maxMessage || (opcode >= 8 && length > 125) {
		return errors.New("G HUB 消息过大")
	}
	frame := make([]byte, 0, 14+length)
	frame = append(frame, 0x80|opcode)
	switch {
	case length < 126:
		frame = append(frame, 0x80|byte(length))
	case length <= 65535:
		frame = append(frame, 0x80|126)
		frame = binary.BigEndian.AppendUint16(frame, uint16(length))
	default:
		frame = append(frame, 0x80|127)
		frame = binary.BigEndian.AppendUint64(frame, uint64(length))
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	frame = append(frame, mask[:]...)
	for i, item := range data {
		frame = append(frame, item^mask[i%len(mask)])
	}
	_, err := ws.conn.Write(frame)
	return err
}

func (ws *socket) receiveText() ([]byte, error) {
	var assembled []byte
	fragmented := false
	for {
		payload, opcode, final, err := ws.frame()
		if err != nil {
			return nil, err
		}
		switch opcode {
		case 8:
			return nil, io.EOF
		case 9:
			if err := ws.send(10, payload); err != nil {
				return nil, err
			}
			continue
		case 10:
			continue
		case 0, 1:
			if (opcode == 0) != fragmented {
				return nil, errors.New("G HUB 消息分片异常")
			}
		default:
			return nil, errors.New("不支持的 G HUB 消息类型")
		}
		if len(assembled)+len(payload) > maxMessage {
			return nil, errors.New("G HUB 消息过大")
		}
		assembled = append(assembled, payload...)
		if final {
			if !utf8.Valid(assembled) {
				return nil, errors.New("G HUB 返回了无效消息")
			}
			return assembled, nil
		}
		fragmented = true
	}
}

func (ws *socket) frame() ([]byte, byte, bool, error) {
	var header [2]byte
	if _, err := io.ReadFull(ws.reader, header[:]); err != nil {
		return nil, 0, false, err
	}
	if header[0]&0x70 != 0 || header[1]&0x80 != 0 {
		return nil, 0, false, errors.New("不支持的 G HUB WebSocket 帧")
	}
	length := uint64(header[1] & 0x7f)
	var extended [8]byte
	switch length {
	case 126:
		if _, err := io.ReadFull(ws.reader, extended[:2]); err != nil {
			return nil, 0, false, err
		}
		length = uint64(binary.BigEndian.Uint16(extended[:2]))
		if length < 126 {
			return nil, 0, false, errors.New("G HUB 帧长度异常")
		}
	case 127:
		if _, err := io.ReadFull(ws.reader, extended[:]); err != nil {
			return nil, 0, false, err
		}
		length = binary.BigEndian.Uint64(extended[:])
		if length <= 65535 {
			return nil, 0, false, errors.New("G HUB 帧长度异常")
		}
	}
	final, opcode := header[0]&0x80 != 0, header[0]&0x0f
	if length > maxMessage || (opcode >= 8 && (!final || length > 125)) {
		return nil, 0, false, fmt.Errorf("G HUB 帧长度异常 (%d)", length)
	}
	payload := make([]byte, length)
	_, err := io.ReadFull(ws.reader, payload)
	return payload, opcode, final, err
}
