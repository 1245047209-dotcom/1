package aula

import "testing"

func TestFindHIDProcedures(t *testing.T) {
	if _, err := loadHID(); err != nil {
		t.Fatal(err)
	}
}
