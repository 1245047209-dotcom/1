package aula

import "testing"

func TestRequestReport(t *testing.T) {
	want := [reportLength]byte{0x13, 0x4A, 19: 0x5D}
	if got := requestReport(); got != want {
		t.Fatalf("battery request = %x, want %x", got, want)
	}
}

func TestValidReport(t *testing.T) {
	for _, test := range []struct {
		name                          string
		level, state, command, length byte
		valid                         bool
	}{
		{"discharging empty", 0, 0x01, 0x4A, 2, true},
		{"discharging full", 100, 0x01, 0x4A, 2, true},
		{"charging measured", 8, 0x10, 0x4A, 2, true},
		{"charging placeholder", 100, 0x10, 0x4A, 2, true},
		{"response command flag", 38, 0x01, 0xCA, 2, true},
		{"unknown power state", 45, 0, 0x4A, 2, false},
		{"out of range level", 101, 1, 0x4A, 2, false},
		{"unexpected command", 45, 1, 0x05, 2, false},
		{"unexpected payload length", 45, 1, 0x4A, 3, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			report := [reportLength]byte{0x13, test.command, 1, 0, test.length, test.level, test.state}
			report[reportLength-1] = checksum(report[:reportLength-1])
			if got := validReport(report[:]); got != test.valid {
				t.Fatalf("validReport(%x) = %t, want %t", report, got, test.valid)
			}
			if validReport(report[:reportLength-1]) {
				t.Fatal("short reply was accepted")
			}
			report[reportLength-1] ^= 1
			if validReport(report[:]) {
				t.Fatal("invalid checksum was accepted")
			}
		})
	}
}
