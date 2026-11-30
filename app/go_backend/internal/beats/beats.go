// Package beats reads battery characteristics from an already paired Beats Studio Buds.
package beats

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	productGet uint16 = 0x013A
	batteryGet uint16 = 0x0430
	studioBuds uint16 = 0x2011
)

var (
	serialService = [16]byte{0x01, 0x11, 0, 0, 0, 0, 0, 0x10, 0x80, 0, 0, 0x80, 0x5f, 0x9b, 0x34, 0xfb}
	fastService   = [16]byte{0x2c, 0xfe, 0x21, 0xdf, 0x15, 0x25, 0xdb, 0x4f, 0x88, 0x86, 0xf1, 0x2c, 0x4d, 0x67, 0x92, 0x7c}
	errProduct    = errors.New("当前配对型号不是已验证的 Beats Studio Buds")
)

// Component describes one left earbud, right earbud, or charging case.
type Component struct {
	Level    *int  `json:"level"`
	Charging *bool `json:"charging"`
}

// Reading contains independent part measurements. Unsupported parts remain unknown.
type Reading struct {
	Level      *int                 `json:"level"`
	Components map[string]Component `json:"components"`
	Connected  bool                 `json:"connected"`
	Status     string               `json:"status"`
	Source     string               `json:"source"`
	Detail     string               `json:"detail"`
	Extra      string               `json:"extra"`
}

type channel interface {
	Send(context.Context, []byte) error
	Recv(context.Context, []byte) (int, error)
	Close()
}

type dialer func(context.Context, uint64, [16]byte) (channel, error)

// Read queries a previously paired Studio Buds. The serial channel only sends
// read-only product and battery requests. Fast Pair fallback only receives.
func Read(ctx context.Context, address string) (Reading, error) {
	number, err := parseAddress(address)
	if err != nil {
		return Reading{}, err
	}
	if err := ensurePaired(ctx, number); err != nil {
		return Reading{}, err
	}
	return read(ctx, number, dialRFCOMM)
}

func parseAddress(address string) (uint64, error) {
	text := strings.NewReplacer(":", "", "-", "").Replace(strings.TrimSpace(address))
	if len(text) != 12 {
		return 0, errors.New("蓝牙地址无效")
	}
	number, err := strconv.ParseUint(text, 16, 48)
	if err != nil || number == 0 {
		return 0, errors.New("蓝牙地址无效")
	}
	return number, nil
}

func read(ctx context.Context, address uint64, dial dialer) (Reading, error) {
	direct, directErr := readDirect(ctx, address, dial)
	if directErr == nil || errors.Is(directErr, errProduct) || ctx.Err() != nil {
		return direct, directErr
	}
	passive, passiveErr := readFastPair(ctx, address, dial)
	if passiveErr == nil {
		return passive, nil
	}
	if err := ctx.Err(); err != nil {
		return Reading{}, err
	}
	return Reading{}, fmt.Errorf("耳机独立电量暂不可用：%s；Fast Pair：%s", directErr, passiveErr)
}

func checksum(data []byte) uint32 {
	var value uint32
	for _, octet := range data {
		value ^= uint32(octet) << 24
		for bit := 0; bit < 8; bit++ {
			if value&0x80000000 != 0 {
				value = (value << 1) ^ 0x04c11db7
			} else {
				value <<= 1
			}
		}
	}
	return value ^ 0xffffffff
}

func queryFrame(sequence byte, opcode uint16) ([]byte, error) {
	if sequence == 0 || (opcode != productGet && opcode != batteryGet) {
		return nil, errors.New("仅允许型号与电量查询")
	}
	data := []byte{0xff, 0xb2, 11, 0, sequence, 0, 0, 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(data[5:7], opcode)
	binary.LittleEndian.PutUint32(data[7:], checksum(data[:7]))
	return data, nil
}

type b2pFrame struct {
	sequence byte
	opcode   uint16
	payload  []byte
}

type b2pParser []byte

func (p *b2pParser) feed(chunk []byte) ([]b2pFrame, error) {
	*p = append(*p, chunk...)
	if len(*p) > 8192 {
		return nil, errors.New("电量数据缓冲区异常")
	}
	var frames []b2pFrame
	for len(*p) >= 4 {
		data := *p
		if data[0] != 0xff || data[1] != 0xb2 {
			*p = data[1:]
			continue
		}
		size := int(binary.LittleEndian.Uint16(data[2:4]))
		if size < 11 || size > 4096 {
			return nil, errors.New("电量数据长度异常")
		}
		if len(data) < size {
			break
		}
		frame := data[:size]
		if checksum(frame[:size-4]) != binary.LittleEndian.Uint32(frame[size-4:]) {
			return nil, errors.New("电量数据校验失败")
		}
		frames = append(frames, b2pFrame{frame[4], binary.LittleEndian.Uint16(frame[5:7]), append([]byte(nil), frame[7:size-4]...)})
		*p = data[size:]
	}
	return frames, nil
}

func query(ctx context.Context, serial channel, parser *b2pParser, sequence byte, opcode uint16) ([]byte, error) {
	deadline, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	data, err := queryFrame(sequence, opcode)
	if err != nil {
		return nil, err
	}
	if err := serial.Send(deadline, data); err != nil {
		return nil, err
	}
	buffer := make([]byte, 4096)
	for {
		size, err := serial.Recv(deadline, buffer)
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return nil, errors.New("耳机未回应电量查询")
		}
		if err != nil {
			return nil, err
		}
		if size == 0 {
			return nil, errors.New("耳机电量通道断开")
		}
		frames, err := parser.feed(buffer[:size])
		if err != nil {
			return nil, err
		}
		for _, frame := range frames {
			if frame.sequence == sequence && frame.opcode == opcode+1 {
				return frame.payload, nil
			}
		}
	}
}

func readDirect(ctx context.Context, address uint64, dial dialer) (Reading, error) {
	stream, err := dial(ctx, address, serialService)
	if err != nil {
		return Reading{}, err
	}
	defer stream.Close()
	var parser b2pParser
	identity, err := query(ctx, stream, &parser, 1, productGet)
	if err != nil {
		return Reading{}, err
	}
	if len(identity) != 3 || identity[0] != 0 || binary.LittleEndian.Uint16(identity[1:]) != studioBuds {
		return Reading{}, errProduct
	}
	payload, err := query(ctx, stream, &parser, 2, batteryGet)
	if err != nil {
		return Reading{}, err
	}
	return directReading(payload)
}

func newReading(source string) Reading {
	return Reading{
		Components: map[string]Component{"left": {}, "right": {}, "case": {}},
		Connected:  true, Status: "未上报电量", Source: source,
	}
}

func part(level byte, charging bool) Component {
	value := int(level)
	return Component{Level: &value, Charging: &charging}
}

func (r *Reading) selectLevel() {
	for _, name := range []string{"left", "right"} {
		if level := r.Components[name].Level; level != nil && (r.Level == nil || *level < *r.Level) {
			r.Level = level
		}
	}
	if r.Level != nil || r.Components["case"].Level != nil {
		r.Status = "已连接"
	}
}

func directReading(payload []byte) (Reading, error) {
	if len(payload) == 0 || payload[0] != 0 {
		return Reading{}, errors.New("耳机拒绝电量查询")
	}
	if len(payload) != 21 {
		return Reading{}, errors.New("此型号的部件电量格式不匹配")
	}
	reading := newReading("Beats 原生查询")
	names := map[byte]string{2: "right", 4: "left", 8: "case"}
	seen := make(map[byte]bool, 3)
	for offset := 1; offset <= 11; offset += 5 {
		kind, marker, level, status, connected := payload[offset], payload[offset+1],
			payload[offset+2], payload[offset+3], payload[offset+4]
		name, known := names[kind]
		if !known || seen[kind] || marker != 1 || connected != 1 {
			return Reading{}, errors.New("部件电量标识异常")
		}
		seen[kind] = true
		switch status {
		case 4:
			continue
		case 0, 1, 2:
		default:
			return Reading{}, errors.New("部件电量状态异常")
		}
		if level > 100 {
			return Reading{}, errors.New("部件电量超出有效范围")
		}
		reading.Components[name] = part(level, status == 1 || (status == 0 && level == 100))
	}
	reading.selectLevel()
	reading.Detail = "Beats 原生查询"
	if reading.Components["case"].Level == nil {
		reading.Detail += " · 充电仓暂不可读取"
	}
	reading.Extra = "各部件取自设备查询回复。不可读取的部件显示 --。"
	return reading, nil
}

func fastPairReading(payload []byte) (Reading, error) {
	if len(payload) != 3 {
		return Reading{}, errors.New("独立电量数据长度异常")
	}
	reading := newReading("Google Fast Pair")
	for i, name := range []string{"left", "right", "case"} {
		value := payload[i]
		level := value & 0x7f
		if level == 127 {
			continue
		}
		if level > 100 {
			return Reading{}, errors.New("独立电量数据超出有效范围")
		}
		reading.Components[name] = part(level, value&0x80 != 0)
	}
	reading.selectLevel()
	reading.Detail = "Fast Pair 独立电量上报 · 充电仓开盖后更新"
	reading.Extra = "充电仓电量来自耳机最近上报的数据，合盖后可能延迟。"
	return reading, nil
}

func readFastPair(ctx context.Context, address uint64, dial dialer) (Reading, error) {
	stream, err := dial(ctx, address, fastService)
	if err != nil {
		return Reading{}, err
	}
	defer stream.Close()
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var pending []byte
	buffer := make([]byte, 4096)
	for {
		count, err := stream.Recv(deadline, buffer)
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return Reading{}, errors.New("耳机暂未上报独立电量，请打开充电仓重试")
		}
		if err != nil {
			return Reading{}, err
		}
		if count == 0 {
			return Reading{}, errors.New("耳机电量通道已断开")
		}
		pending = append(pending, buffer[:count]...)
		if len(pending) > 8192 {
			return Reading{}, errors.New("Fast Pair 数据缓冲区异常")
		}
		for len(pending) >= 4 {
			size := int(binary.BigEndian.Uint16(pending[2:4]))
			if size > 4096 {
				return Reading{}, errors.New("Fast Pair 消息长度异常")
			}
			if len(pending) < size+4 {
				break
			}
			if pending[0] == 3 && pending[1] == 3 {
				return fastPairReading(pending[4 : size+4])
			}
			pending = pending[size+4:]
		}
	}
}
