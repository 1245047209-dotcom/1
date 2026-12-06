//go:build !windows

package aula

import "errors"

// Read is available on Windows.
func Read(string) (Reading, error) {
	return Reading{}, errors.New("F87 Pro HID queries require Windows")
}
