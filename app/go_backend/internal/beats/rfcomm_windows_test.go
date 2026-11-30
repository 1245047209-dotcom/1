package beats

import (
	"bytes"
	"reflect"
	"testing"
	"unsafe"
)

func TestBluetoothWindowsABI(t *testing.T) {
	address := encodeSockaddr(0x112233445566, serialService)
	expected := fixture("200066554433221100000111000000000010800000805f9b34fb00000000")
	if !bytes.Equal(address[:], expected) {
		t.Fatalf("unexpected WinSock address layout %x", address)
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && (unsafe.Sizeof(bluetoothSearch{}) != 40 ||
		unsafe.Sizeof(bluetoothDevice{}) != 560 || unsafe.Sizeof(socketSet{}) != 520 ||
		unsafe.Offsetof(bluetoothDevice{}.Address) != 8 || unsafe.Sizeof(timeval{}) != 8) {
		t.Fatalf("unexpected native Bluetooth layout search=%d device=%d fd_set=%d",
			unsafe.Sizeof(bluetoothSearch{}), unsafe.Sizeof(bluetoothDevice{}), unsafe.Sizeof(socketSet{}))
	}
}

func TestLoadWinSockAndBluetoothAPIsWithoutHardware(t *testing.T) {
	if api, err := sockets(); err != nil || reflect.ValueOf(api.socket).IsNil() {
		t.Fatalf("load WinSock: %+v, %v", api, err)
	}
	if _, err := lookup(); err != nil {
		t.Fatalf("load Bluetooth pairing enumeration: %v", err)
	}
}
