package app

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"nexus.local/backend/internal/devices"
	"nexus.local/backend/internal/store"
)

var errUnchanged = errors.New("设备列表无变化")

func (p *panel) watchDiscovery() {
	models := map[string]bool{}
	for _, name := range devices.CatalogModels() {
		models[strings.ToLower(name)] = true
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for p.ctx.Err() == nil {
		found, err := devices.Discovery(p.ctx, "usb")
		if err == nil {
			var legacy struct {
				Ignored []string `json:"ignored"`
			}
			_ = store.Read(filepath.Join(p.base, "aula_discovery_state.json"), &legacy)
			p.finish(func() { p.applyDiscovered(found, models, legacy.Ignored) })
		}
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (p *panel) applyDiscovered(found []devices.Device, models map[string]bool, legacyIgnored []string) {
	candidates := make([]devices.Device, 0, len(found))
	for _, d := range found {
		if strings.EqualFold(d.Manufacturer, "AULA") && models[strings.ToLower(d.Model)] &&
			!isDefault(d) && p.members.idFor(d) == "" && !ignoredDevice(d.InstanceID, p.members.Ignored, legacyIgnored) {
			candidates = append(candidates, d)
		}
	}
	if len(candidates) == 0 {
		return
	}
	var updated membership
	err := changeMembership(p.base, func(m *membership) error {
		selected := m.Selected
		changed := false
		for _, d := range candidates {
			if m.idFor(d) != "" || ignoredDevice(d.InstanceID, m.Ignored, legacyIgnored) {
				continue
			}
			m.add(d)
			changed = true
		}
		if !changed {
			return errUnchanged
		}
		m.Selected = selected
		updated = *m
		return nil
	})
	if err == nil {
		p.members = updated
		p.refresh()
	}
}

func ignoredDevice(id string, groups ...[]string) bool {
	for _, group := range groups {
		for _, value := range group {
			if strings.EqualFold(value, id) {
				return true
			}
		}
	}
	return false
}
