package beats

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"testing"
)

func fixture(hexText string) []byte {
	data, err := hex.DecodeString(hexText)
	if err != nil {
		panic(err)
	}
	return data
}

func reply(sequence byte, opcode uint16, payload []byte) []byte {
	data := make([]byte, 11+len(payload))
	data[0], data[1], data[4] = 0xff, 0xb2, sequence
	binary.LittleEndian.PutUint16(data[2:4], uint16(len(data)))
	binary.LittleEndian.PutUint16(data[5:7], opcode)
	copy(data[7:], payload)
	binary.LittleEndian.PutUint32(data[len(data)-4:], checksum(data[:len(data)-4]))
	return data
}

func TestReadOnlyQueryFrames(t *testing.T) {
	for opcode, want := range map[uint16]string{
		productGet: "ffb20b00013a01b29e9a3b",
		batteryGet: "ffb20b000130048428e506",
	} {
		got, err := queryFrame(1, opcode)
		if err != nil || hex.EncodeToString(got) != want {
			t.Fatalf("query %#x got %x, %v; want %s", opcode, got, err, want)
		}
	}
	for _, opcode := range []uint16{0x0008, 0x0154, 0x015a, 0x0434} {
		if _, err := queryFrame(1, opcode); err == nil {
			t.Fatalf("unexpected permitted opcode %#x", opcode)
		}
	}
}

func TestFragmentedAndUnrelatedReplies(t *testing.T) {
	p := b2pParser{}
	message := fixture("ffb20e00013b010011206b77dd53")
	for index, octet := range message {
		data, err := p.feed([]byte{octet})
		if err != nil {
			t.Fatal(err)
		}
		if index < len(message)-1 && len(data) != 0 {
			t.Fatal("parser accepted an incomplete message")
		}
		if index == len(message)-1 && (len(data) != 1 || data[0].sequence != 1 || data[0].opcode != productGet+1 ||
			hex.EncodeToString(data[0].payload) != "001120") {
			t.Fatalf("unexpected message %+v", data)
		}
	}
	message[8] ^= 1
	if _, err := p.feed(message); err == nil {
		t.Fatal("parser accepted an invalid CRC")
	}
}

func TestDirectIndependentComponentLevels(t *testing.T) {
	reading, err := directReading(fixture("0002013f0201040100040108010004010200000003"))
	if err != nil {
		t.Fatal(err)
	}
	if reading.Level == nil || *reading.Level != 63 || reading.Components["case"].Level != nil ||
		reading.Components["left"].Charging != nil || *reading.Components["right"].Charging {
		t.Fatalf("unknown components or percentage lost: %+v", reading)
	}
	reading, err = directReading(fixture("000201580101040164000108016301010102000101"))
	if err != nil {
		t.Fatal(err)
	}
	if got := reading.Components["left"]; got.Level == nil || *got.Level != 100 || got.Charging == nil || !*got.Charging {
		t.Fatalf("docked left Bud should be at 100%% with a charging marker: %+v", got)
	}
	if got := reading.Components["case"]; got.Level == nil || *got.Level != 99 || got.Charging == nil || !*got.Charging {
		t.Fatalf("docked case reading missing: %+v", got)
	}
}

type testChannel struct {
	sent   [][]byte
	reads  [][]byte
	closed bool
}

func (c *testChannel) Send(_ context.Context, data []byte) error {
	c.sent = append(c.sent, append([]byte(nil), data...))
	return nil
}
func (c *testChannel) Recv(_ context.Context, buffer []byte) (int, error) {
	if len(c.reads) == 0 {
		return 0, io.EOF
	}
	size := copy(buffer, c.reads[0])
	c.reads = c.reads[1:]
	return size, nil
}
func (c *testChannel) Close() { c.closed = true }

func TestProductRequiredBeforeBatteryQuery(t *testing.T) {
	c := &testChannel{reads: [][]byte{reply(1, productGet+1, []byte{0, 0xff, 0xff})}}
	dials := 0
	_, err := read(context.Background(), 1, func(context.Context, uint64, [16]byte) (channel, error) {
		dials++
		return c, nil
	})
	if !errors.Is(err, errProduct) || dials != 1 || len(c.sent) != 1 ||
		binary.LittleEndian.Uint16(c.sent[0][5:7]) != productGet || !c.closed {
		t.Fatalf("read sent battery or fallback queries for an unverified product: %v, %d, %x", err, dials, c.sent)
	}
	c = &testChannel{reads: [][]byte{
		reply(99, productGet+1, []byte{0, 0xff, 0xff}),
		reply(1, productGet+1, []byte{0, 0x11, 0x20}),
		reply(2, batteryGet+1, fixture("0002013f0201040100040108010004010200000003")),
	}}
	got, err := read(context.Background(), 1, func(context.Context, uint64, [16]byte) (channel, error) { return c, nil })
	if err != nil || got.Level == nil || *got.Level != 63 || len(c.sent) != 2 ||
		binary.LittleEndian.Uint16(c.sent[1][5:7]) != batteryGet || !c.closed {
		t.Fatalf("product-verified serial query failed: %+v, %v, %x", got, err, c.sent)
	}
}

func TestFastPairFallbackIsPassive(t *testing.T) {
	fast := &testChannel{reads: [][]byte{{3, 3, 0}, {3, 0x80 | 60, 83, 0xff}}}
	got, err := read(context.Background(), 1, func(_ context.Context, _ uint64, service [16]byte) (channel, error) {
		if service == serialService {
			return nil, errors.New("serial service not available")
		}
		if service != fastService {
			t.Fatalf("unexpected service %x", service)
		}
		return fast, nil
	})
	if err != nil || got.Level == nil || *got.Level != 60 || got.Source != "Google Fast Pair" ||
		got.Components["case"].Level != nil || len(fast.sent) != 0 || !fast.closed {
		t.Fatalf("passive read got %+v, %v, sent %x", got, err, fast.sent)
	}
}
