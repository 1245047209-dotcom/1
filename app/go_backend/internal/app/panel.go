package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"nexus.local/backend/internal/devices"
	"nexus.local/backend/internal/tray"
)

type action struct {
	Name        string   `json:"action"`
	ID          string   `json:"id"`
	IDs         []string `json:"ids"`
	HWND        uintptr  `json:"hwnd"`
	Interval    int      `json:"interval"`
	AutoRefresh bool     `json:"autoRefresh"`
	Autostart   bool     `json:"autostart"`
	LowBattery  bool     `json:"lowBatteryAlert"`
	GPU         bool     `json:"gpuAnimation"`
	Theme       string   `json:"themeMode"`
	Font        string   `json:"uiFont"`
	Glass       bool     `json:"glassBackdrop"`
	GlassLevel  *float64 `json:"glassLevel"`
	SearchMode  string   `json:"mode"`
	ShowOther   bool     `json:"showOther"`
	InstanceID  string   `json:"instanceId"`
	Model       string   `json:"model"`
	Variant     int      `json:"variant"`
	Manual      bool     `json:"manual"`
	Enabled     bool     `json:"enabled"`
}

type panel struct {
	ctx                              context.Context
	base, executable, version        string
	jobs                             chan func()
	encoder                          *json.Encoder
	sendErr                          error
	cfg                              config
	members                          membership
	readings                         map[string]observation
	lastRefresh                      time.Time
	refreshing, refreshPending, quit bool
	runtimeHours                     *float64
	search                           searchSession
	updater                          updateSession
}

func (p *panel) send(msg message) {
	if p.sendErr == nil {
		p.sendErr = p.encoder.Encode(msg)
	}
}

func (p *panel) finish(job func()) {
	select {
	case p.jobs <- job:
	case <-p.ctx.Done():
	}
}

func readActions(scanner *bufio.Scanner, events chan<- action, ctx context.Context) {
	defer close(events)
	scanner.Buffer(make([]byte, 4096), 256<<10)
	for scanner.Scan() {
		var event action
		if json.Unmarshal(scanner.Bytes(), &event) != nil || event.Name == "" {
			continue
		}
		select {
		case events <- event:
		case <-ctx.Done():
			return
		}
	}
}

func runPanel(ctx context.Context, base, executable, version string, keepWarm, updates bool) error {
	release, primary, err := claim(base, "panel")
	if err != nil {
		return err
	}
	defer release()
	if !primary {
		if updates {
			_ = requestPanel(base, "open-update.request")
		}
		activatePanel(base)
		return nil
	}
	_ = os.Remove(filepath.Join(base, "close-panel.request"))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cfg := readConfig(base)
	args := []string{"--backend-pid", strconv.Itoa(os.Getpid()), "--font", cfg.Font,
		"--glass-level", strconv.FormatFloat(cfg.GlassLevel, 'f', 3, 64)}
	if cfg.Theme == "light" || cfg.Theme == "dark" {
		args = append(args, "--"+cfg.Theme)
	}
	if !cfg.Glass {
		args = append(args, "--glass-off")
	}
	if keepWarm {
		args = append(args, "--keep-warm")
	}
	command := exec.CommandContext(ctx, filepath.Join(base, "native", "NexusNative.exe"), args...)
	command.Dir = base
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	in, err := command.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := command.StdoutPipe()
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("无法启动 Nexus 原生界面: %w", err)
	}
	waited := false
	wait := func() error { waited = true; return command.Wait() }
	defer func() {
		if !waited {
			_ = command.Process.Kill()
			_ = wait()
		}
	}()
	activityStop := beginActivity(ctx, base)
	defer activityStop()
	members, membershipErr := readMembership(base)
	p := &panel{ctx: ctx, base: base, executable: executable, version: version, encoder: json.NewEncoder(in), cfg: cfg,
		members: members, readings: map[string]observation{}, jobs: make(chan func(), 16)}
	events := make(chan action, 8)
	go readActions(bufio.NewScanner(out), events, ctx)
	startup := time.NewTimer(12 * time.Second)
	defer startup.Stop()
	clock := time.NewTicker(time.Second)
	defer clock.Stop()
	ready := false
	lastProjection := time.Time{}
	lastSystemDark := windowsDark()
	for !p.quit && p.sendErr == nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-startup.C:
			if !ready {
				return errors.New("Nexus 原生窗口启动超时")
			}
		case event, ok := <-events:
			if !ok {
				if ready {
					return wait()
				}
				return errors.New("Nexus 原生窗口启动失败")
			}
			if event.Name == "ready" && !ready {
				if !registerWindow(base, event.HWND, command.Process.Pid) {
					return errors.New("无法登记 Nexus 原生窗口")
				}
				ready = true
				startup.Stop()
				p.send(p.snapshot())
				p.refresh()
				go p.watchDiscovery()
				if membershipErr != nil {
					p.send(message{"type": "toolFeedback", "feedback": "无法读取设备列表，原文件已保留"})
				}
				if updates || takeRequest(base, "open-update.request") {
					p.openUpdates()
				} else {
					p.checkUpdate(false)
				}
				continue
			}
			if ready {
				p.handle(event)
			}
		case job := <-p.jobs:
			job()
		case <-clock.C:
			if !ready {
				continue
			}
			if takeRequest(base, "close-panel.request") {
				p.send(message{"type": "close"})
				continue
			}
			if takeRequest(base, "open-update.request") {
				p.openUpdates()
			}
			if p.cfg.AutoRefresh && time.Since(p.lastRefresh) >= time.Duration(p.cfg.Interval)*time.Second && !p.refreshing {
				p.refresh()
			}
			if time.Since(lastProjection) >= 5*time.Second {
				lastProjection = time.Now()
				changed := false
				if obs, ok := p.readings[defaultID]; ok {
					hours := runtimeView(p.base, obs.reading, lastProjection)
					changed = remaining(hours) != remaining(p.runtimeHours)
					p.runtimeHours = hours
				}
				if p.cfg.Theme == "system" {
					dark := windowsDark()
					changed = changed || dark != lastSystemDark
					lastSystemDark = dark
				}
				if changed {
					p.send(p.snapshot())
				}
			}
		}
	}
	if p.quit {
		return wait()
	}
	return p.sendErr
}

func requestPanel(base, name string) error {
	file, err := os.OpenFile(filepath.Join(base, name), os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return file.Close()
}

func takeRequest(base, name string) bool { return os.Remove(filepath.Join(base, name)) == nil }

func (p *panel) toolFeedback(text string, err error) {
	if err != nil {
		text = err.Error()
	}
	p.send(message{"type": "toolFeedback", "feedback": text})
}

func (p *panel) refresh() {
	if p.refreshing {
		p.refreshPending = true
		return
	}
	p.refreshing = true
	p.send(p.snapshot())
	entries := p.members.entries()
	go func() {
		results := make(map[string]devices.Reading, len(entries))
		for _, device := range entries {
			if p.ctx.Err() != nil {
				return
			}
			results[device.ID] = devices.Read(p.ctx, device)
		}
		now := time.Now()
		var hours *float64
		if reading, ok := results[defaultID]; ok {
			hours = recordUsage(p.base, reading, now)
		}
		p.finish(func() {
			for key, result := range results {
				old := p.readings[key]
				trend := old.trend
				if result.Level != nil && result.Error == "" && (len(trend) == 0 || trend[len(trend)-1] != *result.Level) {
					trend = append(trend, *result.Level)
					if len(trend) > 24 {
						trend = trend[len(trend)-24:]
					}
				}
				p.readings[key] = observation{reading: result, at: now, trend: trend}
			}
			p.runtimeHours, p.lastRefresh, p.refreshing = hours, now, false
			p.send(p.snapshot())
			if p.refreshPending {
				p.refreshPending = false
				p.refresh()
			}
		})
	}()
}

func (p *panel) settings() message {
	start, err := tray.AutostartEnabled()
	if err != nil {
		start = p.cfg.Autostart
	}
	fields := p.updateFields()
	fields["type"], fields["themeMode"], fields["font"] = "settings", p.cfg.Theme, p.cfg.Font
	fields["glassBackdrop"], fields["glassLevel"] = p.cfg.Glass, p.cfg.GlassLevel
	fields["interval"], fields["autoRefresh"], fields["autostart"] = p.cfg.Interval, p.cfg.AutoRefresh, start
	fields["lowBatteryAlert"], fields["gpuAnimation"] = p.cfg.LowBattery, p.cfg.GPU
	fields["updateAutoCheck"] = readUpdateState(p.base).AutoCheck
	return fields
}

func (p *panel) saveSettings(event action) {
	next := config{Interval: event.Interval, AutoRefresh: event.AutoRefresh, Autostart: event.Autostart,
		LowBattery: event.LowBattery, GPU: event.GPU, Theme: event.Theme, Font: event.Font, Glass: event.Glass, GlassLevel: p.cfg.GlassLevel}
	if event.GlassLevel != nil {
		next.GlassLevel = *event.GlassLevel
	}
	next = cleanConfig(next)
	answer := message{"type": "settingsSaved", "ok": false}
	old, err := tray.AutostartEnabled()
	changed := err == nil && old != next.Autostart
	if changed {
		err = tray.SetAutostart(p.executable, next.Autostart)
	}
	if err == nil {
		err = changeConfig(p.base, func(c *config) error { *c = next; return nil })
		if err != nil && changed {
			_ = tray.SetAutostart(p.executable, old)
		}
	}
	if err != nil {
		answer["error"] = "无法保存设置：" + err.Error()
	} else {
		p.cfg = next
		tray.Reload(p.base)
		answer["ok"] = true
	}
	p.send(answer)
	if err == nil {
		p.send(p.snapshot())
	}
}

func (p *panel) updateMembers(edit func(*membership)) error {
	var updated membership
	err := changeMembership(p.base, func(m *membership) error { edit(m); updated = *m; return nil })
	if err == nil {
		p.members = updated
		tray.Reload(p.base)
	}
	return err
}

func (p *panel) handle(event action) {
	switch event.Name {
	case "close":
		p.quit = true
	case "shown":
		p.send(p.snapshot())
	case "refresh":
		p.refresh()
	case "settings":
		p.send(message{"type": "openSettings", "page": "settings"})
	case "updates":
		p.openUpdates()
	case "add":
		p.send(message{"type": "openAdd"})
	case "remove":
		if err := p.updateMembers(func(m *membership) { m.remove(event.ID) }); err != nil {
			p.toolFeedback("", err)
		}
		p.send(p.snapshot())
	case "reorder":
		if err := p.updateMembers(func(m *membership) {
			known := map[string]bool{}
			for _, d := range m.entries() {
				known[d.ID] = true
			}
			m.Order = nil
			for _, id := range event.IDs {
				if known[id] {
					m.Order = append(m.Order, id)
					delete(known, id)
				}
			}
		}); err != nil {
			p.toolFeedback("", err)
		}
		p.send(p.snapshot())
	case "querySettings":
		p.send(p.settings())
	case "saveSettings":
		p.saveSettings(event)
	case "testAlert":
		if tray.NotifyLowBattery(p.base, 8, true) {
			p.toolFeedback("已发送测试提醒", nil)
		} else {
			p.toolFeedback("请启动电量托盘后重试", nil)
		}
	case "rebuildLinks":
		p.toolFeedback("桌面入口已更新", tray.RebuildDesktopLinks(p.executable, filepath.Join(p.base, "assets", "nexus.ico")))
	case "openReleases":
		p.toolFeedback("已打开发布记录", openURL(releasesURL))
	case "searchScan", "searchShowOther", "searchSetModel", "searchSetVariant", "searchAdd":
		p.handleSearch(event)
	case "updateCheck", "updatePrimary", "updateIgnore", "updateInstall", "updateAuto":
		p.handleUpdate(event)
	}
}

func currentVersion(base string) string {
	data, err := os.ReadFile(filepath.Join(base, "VERSION"))
	if err != nil {
		return "v74.3"
	}
	return strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
}
