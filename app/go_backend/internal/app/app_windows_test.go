package app

import (
	"nexus.local/backend/internal/devices"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLegacyMembershipKeepsIDsAndOrder(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "added_devices.json")
	data := `{"version":1,"selected":"aula-f87-default","view":"all","default_visible":true,"device_order":["saved","aula-f87-default"],"ignored_instances":[],"devices":[{"id":"saved","instance_id":"a","model":"G304","manufacturer":"Logitech","hardware_id":"046D:C53F","category":"鼠标","wireless":true}]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := readMembership(base)
	if err != nil || len(m.entries()) != 2 || m.entries()[0].ID != "saved" || m.entries()[0].Transport != "usb" {
		t.Fatalf("membership=%+v, %v", m, err)
	}
	if err := changeMembership(base, func(m *membership) error { m.remove(defaultID); return nil }); err != nil {
		t.Fatal(err)
	}
	m, err = readMembership(base)
	if err != nil || m.DefaultVisible || m.Selected != "saved" {
		t.Fatalf("membership=%+v, %v", m, err)
	}
}

func TestSnapshotPreservesChargingWithoutInventingBatteryLevel(t *testing.T) {
	p := panel{base: t.TempDir(), cfg: defaultConfig(), members: defaultMembership(), readings: map[string]observation{
		defaultID: {reading: devices.Reading{Status: "充电中", Source: "狼蛛 2.4G 电量协议"}, at: time.Now()},
	}}
	msg := p.snapshot()
	rings := msg["rings"].([]message)
	if len(rings) != 1 || rings[0]["level"].(*int) != nil || rings[0]["charging"] != true {
		t.Fatalf("rings = %#v", rings)
	}
	if msg["summaryLow"] != false {
		t.Fatal("charging flagged low")
	}
}
