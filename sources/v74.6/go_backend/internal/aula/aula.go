// Package aula reads the battery report from a verified F87 Pro HID collection.
package aula

import "errors"

const reportLength = 20

var ErrNoReport = errors.New("键盘没有有效回复，请确认处于 2.4G 模式并按键唤醒")

// Reading carries the complete validated HID reply for the existing battery parser.
type Reading struct {
	Raw []byte `json:"raw"`
}

func requestReport() [reportLength]byte {
	var report [reportLength]byte
	report[0], report[1] = 0x13, 0x4A
	report[reportLength-1] = checksum(report[:reportLength-1])
	return report
}

func checksum(data []byte) byte {
	var sum byte
	for _, value := range data {
		sum += value
	}
	return sum
}

func validReport(report []byte) bool {
	if len(report) != reportLength || report[0] != 0x13 || report[1]&0x7F != 0x4A ||
		report[2] != 1 || report[3] != 0 || report[4] != 2 || report[5] > 100 {
		return false
	}
	return (report[6] == 0x01 || report[6] == 0x10) && report[reportLength-1] == checksum(report[:reportLength-1])
}
