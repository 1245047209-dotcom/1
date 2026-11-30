package devices

import (
	"bytes"
	"testing"
	"unsafe"
)

func TestWindowsStructureSizes(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("Nexus targets Windows x64")
	}
	for name, size := range map[string][2]uintptr{
		"SP_DEVINFO_DATA":                {unsafe.Sizeof(devInfo{}), 32},
		"SP_DEVICE_INTERFACE_DATA":       {unsafe.Sizeof(interfaceInfo{}), 32},
		"BLUETOOTH_DEVICE_SEARCH_PARAMS": {unsafe.Sizeof(bthSearchParams{}), 40},
		"BLUETOOTH_DEVICE_INFO":          {unsafe.Sizeof(bthDeviceInfo{}), 560},
		"HIDP_CAPS":                      {unsafe.Sizeof(hidCaps{}), 64},
	} {
		if size[0] != size[1] {
			t.Errorf("%s layout = %d bytes, want %d", name, size[0], size[1])
		}
	}
}

func TestCompxPayloadValidatesIdentityReply(t *testing.T) {
	report := make([]byte, 20)
	copy(report, []byte{0x13, 0x05, 1, 0, 6, 3, 0, 0, 0, 1, 0x0B})
	report[19] = checksum(report[:19])
	if got := compxPayload(report, 5, 6); !bytes.Equal(got, []byte{3, 0, 0, 0, 1, 0x0B}) {
		t.Fatalf("identity = %X", got)
	}
	if got := compxPayload(report, 0x4A, 2); got != nil {
		t.Fatalf("battery decoder accepted identity packet: %X", got)
	}
	report[19] ^= 0x40
	if got := compxPayload(report, 5, 6); got != nil {
		t.Fatalf("decoder accepted invalid checksum: %X", got)
	}
}

func TestSonixChunkRejectsWrongReportAddress(t *testing.T) {
	report := []byte{0, 0x55, 0x10, 4, 0x10, 0, 0, 0, 0, 8, 72, 1}
	if got := sonixChunk(report, 0x10, 0x10, 3); !bytes.Equal(got, []byte{8, 72, 1}) {
		t.Fatalf("device info = %X", got)
	}
	if got := sonixChunk(report, 0x10, 0, 3); got != nil {
		t.Fatalf("decoder accepted stale chunk: %X", got)
	}
}

func TestHIDPPMatchingTransactionAndError(t *testing.T) {
	packet := make([]byte, 20)
	copy(packet, []byte{0x11, 1, 6, 0x18, 74, 50, 0})
	payload, err := hidppReply(packet, 6, 0x18)
	if err != nil || payload == nil || payload[0] != 74 {
		t.Fatalf("%X: %v", payload, err)
	}
	if payload, _ := hidppReply(packet, 6, 0x19); payload != nil {
		t.Fatal("matched another transaction")
	}
	if _, err := hidppReply([]byte{0x10, 1, 0xFF, 6, 0x18, 4}, 6, 0x18); err == nil {
		t.Fatal("ignored a matching HID++ error")
	}
	if estimateProVoltage(4003) != 82 || estimateProVoltage(3600) != 2 {
		t.Fatal("unexpected PRO WIRELESS voltage calibration")
	}
}
