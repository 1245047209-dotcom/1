package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"nexus.local/backend/internal/devices"
	"nexus.local/backend/internal/store"
)

const defaultID = "aula-f87-default"

type config struct {
	Interval    int     `json:"interval"`
	AutoRefresh bool    `json:"panel_auto_refresh"`
	Autostart   bool    `json:"autostart"`
	LowBattery  bool    `json:"low_battery_alert"`
	GPU         bool    `json:"gpu_animation"`
	Theme       string  `json:"theme"`
	Font        string  `json:"ui_font"`
	GlassLevel  float64 `json:"glass_level"`
	Glass       bool    `json:"glass_backdrop"`
}

func defaultConfig() config {
	return config{Interval: 60, AutoRefresh: true, Autostart: true, LowBattery: true,
		GPU: true, Theme: "system", Font: "system", GlassLevel: .48, Glass: true}
}

func cleanInterval(interval int) int {
	switch interval {
	case 30, 60, 120, 300, 600, 1800:
		return interval
	}
	return 60
}

func cleanConfig(c config) config {
	c.Interval = cleanInterval(c.Interval)
	if c.Theme != "light" && c.Theme != "dark" {
		c.Theme = "system"
	}
	if c.Font == "" || len(c.Font) > 32 || strings.ContainsRune(c.Font, 0) {
		c.Font = "system"
	}
	c.GlassLevel = max(0, min(1, c.GlassLevel))
	return c
}

func readConfig(base string) config {
	c := defaultConfig()
	if err := store.Read(filepath.Join(base, "tray_config.json"), &c); err != nil {
		return defaultConfig()
	}
	return cleanConfig(c)
}

func changeConfig(base string, edit func(*config) error) error {
	return store.Change(filepath.Join(base, "tray_config.json"), defaultConfig(), edit)
}

type membership struct {
	Version        int              `json:"version"`
	Selected       string           `json:"selected"`
	View           string           `json:"view"`
	DefaultVisible bool             `json:"default_visible"`
	Ignored        []string         `json:"ignored_instances"`
	Order          []string         `json:"device_order,omitempty"`
	Devices        []devices.Device `json:"devices"`
}

func defaultMembership() membership {
	return membership{Version: 1, Selected: defaultID, DefaultVisible: true, View: "all",
		Ignored: []string{}, Devices: []devices.Device{}}
}

func (m *membership) valid() error {
	if m.Version != 1 || m.Devices == nil {
		return errors.New("设备列表格式不正确")
	}
	identities, ids := map[string]bool{}, map[string]bool{defaultID: true}
	for i := range m.Devices {
		device := &m.Devices[i]
		if device.Transport == "" {
			device.Transport = "usb"
		}
		key := strings.ToUpper(device.InstanceID)
		if device.ID == "" || key == "" || ids[device.ID] || identities[key] ||
			(device.Transport != "usb" && device.Transport != "bluetooth") || device.ProductVariant < 0 || device.ProductVariant >= 50 {
			return errors.New("设备标识无效或重复")
		}
		ids[device.ID], identities[key] = true, true
	}
	return nil
}

func readMembership(base string) (membership, error) {
	m := defaultMembership()
	err := store.Read(filepath.Join(base, "added_devices.json"), &m)
	if err == nil {
		err = m.valid()
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return defaultMembership(), err
	}
	return m, nil
}

func changeMembership(base string, edit func(*membership) error) error {
	return store.Change(filepath.Join(base, "added_devices.json"), defaultMembership(), func(m *membership) error {
		if err := m.valid(); err != nil {
			return err
		}
		return edit(m)
	})
}

func (m membership) entries() []devices.Device {
	all := make([]devices.Device, 0, 1+len(m.Devices))
	if m.DefaultVisible {
		all = append(all, devices.Default())
	}
	all = append(all, m.Devices...)
	rank := make(map[string]int, len(m.Order))
	for i, id := range m.Order {
		rank[id] = i
	}
	position := func(id string) int {
		if pos, ok := rank[id]; ok {
			return pos
		}
		return len(m.Order)
	}
	sort.SliceStable(all, func(i, j int) bool { return position(all[i].ID) < position(all[j].ID) })
	return all
}

func (m *membership) idFor(device devices.Device) string {
	for _, old := range m.Devices {
		if strings.EqualFold(old.InstanceID, device.InstanceID) {
			return old.ID
		}
	}
	if m.DefaultVisible && isDefault(device) {
		return defaultID
	}
	return ""
}

func isDefault(device devices.Device) bool {
	return device.Transport == "usb" && strings.EqualFold(device.HardwareID, "3554:FA09") && strings.EqualFold(device.Model, "F87 Pro")
}

func (m *membership) add(device devices.Device) {
	device.Paths, device.Connected, device.Battery = nil, nil, nil
	for i, key := range m.Ignored {
		if strings.EqualFold(key, device.InstanceID) {
			m.Ignored = append(m.Ignored[:i], m.Ignored[i+1:]...)
			break
		}
	}
	for i := range m.Devices {
		old := &m.Devices[i]
		if strings.EqualFold(old.InstanceID, device.InstanceID) {
			device.ID = old.ID
			*old = device
			m.Selected = device.ID
			return
		}
	}
	if isDefault(device) && device.ProductVariant == 0 {
		m.DefaultVisible, m.Selected = true, defaultID
		return
	}
	hash := sha256.Sum256([]byte(strings.ToUpper(device.Transport + ":" + device.InstanceID)))
	device.ID = fmt.Sprintf("%x", hash[:16])
	m.Devices = append(m.Devices, device)
	m.Selected = device.ID
}

func (m *membership) remove(id string) {
	if id == defaultID {
		m.DefaultVisible = false
	} else {
		for i, device := range m.Devices {
			if device.ID == id {
				m.Ignored = append(m.Ignored, strings.ToLower(device.InstanceID))
				m.Devices = append(m.Devices[:i], m.Devices[i+1:]...)
				break
			}
		}
	}
	if m.Selected == id {
		m.Selected = ""
		if entries := m.entries(); len(entries) > 0 {
			m.Selected = entries[0].ID
		}
	}
}

func unixSeconds(now time.Time) float64 { return float64(now.UnixNano()) / 1e9 }
