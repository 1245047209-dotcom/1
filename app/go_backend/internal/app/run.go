// Package app is the Nexus Windows backend used by the panel, tray and launchers.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"nexus.local/backend/internal/activity"
	"nexus.local/backend/internal/devices"
	"nexus.local/backend/internal/store"
	"nexus.local/backend/internal/tray"
	"nexus.local/backend/internal/update"
	"nexus.local/backend/internal/usage"
)

func beginActivity(ctx context.Context, base string) func() {
	ctx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for ctx.Err() == nil {
			closeLock, primary, err := claim(base, "activity")
			if err != nil {
				return
			}
			if primary {
				defer closeLock()
				_ = activity.Run(ctx, filepath.Join(base, "battery_activity.json"))
				return
			}
			closeLock()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(time.Second):
		}
	}
}

func recordUsage(base string, reading devices.Reading, now time.Time) *float64 {
	if !reading.OK() {
		return nil
	}
	activityValue := activity.Read(filepath.Join(base, "battery_activity.json"), now)
	var hours *float64
	err := store.Change(filepath.Join(base, "battery_usage.json"), json.RawMessage(nil), func(state *json.RawMessage) error {
		result, err := usage.Calculate(usage.Request{Mode: "observe", State: *state, Level: reading.Level, Valid: true,
			Charging: charging(reading), Now: unixSeconds(now), Activity: activityValue})
		if err != nil {
			return err
		}
		hours = result.Hours
		*state, err = json.Marshal(result.State)
		return err
	})
	if err != nil {
		return nil
	}
	return hours
}

func runtimeView(base string, reading devices.Reading, now time.Time) *float64 {
	if !reading.OK() || charging(reading) {
		return nil
	}
	var state json.RawMessage
	_ = store.Read(filepath.Join(base, "battery_usage.json"), &state)
	res, err := usage.Calculate(usage.Request{Mode: "view", State: state, Level: reading.Level, Valid: true,
		Now: unixSeconds(now), Activity: activity.Read(filepath.Join(base, "battery_activity.json"), now)})
	if err != nil {
		return nil
	}
	return res.Hours
}

func trayReading(ctx context.Context, base string) (devices.Device, devices.Reading) {
	m, _ := readMembership(base)
	if m.DefaultVisible {
		d := devices.Default()
		result := devices.Read(ctx, d)
		if result.OK() {
			recordUsage(base, result, time.Now())
			return d, result
		}
		for _, candidate := range m.Devices {
			if candidate.Transport == "usb" && candidate.HardwareID == "0C45:FEFE" {
				read := devices.Read(ctx, candidate)
				if read.OK() {
					return candidate, read
				}
			}
		}
		return d, result
	}
	for _, d := range m.entries() {
		read := devices.Read(ctx, d)
		if read.OK() {
			return d, read
		}
	}
	return devices.Device{}, devices.Reading{Error: "未找到可读取电量的设备"}
}

func runTray(ctx context.Context, base, executable, version string) error {
	if tray.Running(base) {
		return nil
	}
	stop := beginActivity(ctx, base)
	defer stop()
	return tray.Run(ctx, tray.Options{
		Identity: base, Title: "Nexus 外设电量中心", IconPath: filepath.Join(base, "assets", "nexus.ico"),
		Interval:     time.Duration(readConfig(base).Interval) * time.Second,
		OpenPanel:    func() { _ = startApplication(executable) },
		OpenUpdate:   func() { _ = startApplication(executable, "--updates") },
		LoadInterval: func() time.Duration { return time.Duration(readConfig(base).Interval) * time.Second },
		SetInterval: func(interval time.Duration) error {
			return changeConfig(base, func(c *config) error { c.Interval = cleanInterval(int(interval.Seconds())); return nil })
		},
		Refresh: func(ctx context.Context) (tray.Snapshot, error) {
			d, reading := trayReading(ctx, base)
			name := title(d)
			if name == "" {
				name = "Nexus 外设电量中心"
			}
			text := name + " · " + levelText(reading.Level) + " · " + power(reading)
			if reading.Error != "" {
				text = name + " · " + reading.Error
			}
			return tray.Snapshot{Tooltip: text, Device: name, Level: reading.Level, Charging: charging(reading), LowBatteryAlert: readConfig(base).LowBattery}, nil
		},
		CheckUpdate: func(ctx context.Context) (string, error) {
			release, err := checkRelease(ctx, base, version, false)
			if errors.Is(err, errCheckSkipped) {
				return "", nil
			}
			if err != nil || release == nil {
				return "", err
			}
			return release.Tag, nil
		},
		MarkUpdateNotified: func(tag string) {
			_ = changeUpdateState(base, func(s *update.State) error { s.NotifiedTag = tag; return nil })
		},
		Log: func(err error) { logFailure(base, err) },
	})
}

func logFailure(base string, err error) {
	if err == nil {
		return
	}
	file, openErr := os.OpenFile(filepath.Join(base, "nexus-backend.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if openErr != nil {
		return
	}
	defer file.Close()
	_, _ = fmt.Fprintf(file, "%s %v\n", time.Now().Format(time.RFC3339), err)
}

func command(ctx context.Context, base, executable string, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("Nexus", flag.ContinueOnError)
	flags.SetOutput(out)
	background := flags.Bool("tray", false, "启动电量托盘")
	keepWarm := flags.Bool("keep-warm", false, "关窗后短时保留主窗口")
	updates := flags.Bool("updates", false, "打开软件更新")
	checkUpdates := flags.Bool("check-updates", false, "打开软件更新")
	once := flags.Bool("once", false, "查询一次电量")
	diagnose := flags.Bool("diagnose-v2d", false, "查询 F87 Pro V2D 接收器")
	links := flags.Bool("install-links", false, "重建设备入口")
	start := flags.String("autostart", "", "开机自启: on、off、status")
	shutdown := flags.Bool("shutdown", false, "关闭当前安装的窗口与托盘")
	uninstall := flags.Bool("uninstall", false, "关闭当前安装并移除开机自启入口")
	migrateAutostart := flags.Bool("migrate-autostart", false, "迁移当前安装的旧版开机自启入口")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("无法识别启动参数")
	}
	if *shutdown || *uninstall {
		if findPanel(base) != 0 {
			_ = requestPanel(base, "close-panel.request")
			closePanel(base)
		}
		tray.RequestQuit(base)
		deadline := time.Now().Add(12 * time.Second)
		for findPanel(base) != 0 || tray.Running(base) {
			if time.Now().After(deadline) {
				return errors.New("请先退出 Nexus 窗口和托盘再重试")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		if *uninstall {
			return tray.RemoveOwnedAutostart(executable)
		}
		return nil
	}
	if *migrateAutostart {
		return tray.MigrateAutostart(base, executable)
	}
	if *start != "" {
		switch *start {
		case "on", "off":
			return tray.SetAutostart(executable, *start == "on")
		case "status":
			enabled, err := tray.AutostartEnabled()
			if err == nil {
				fmt.Fprintln(out, enabled)
			}
			return err
		default:
			return errors.New("开机自启参数应为 on、off 或 status")
		}
	}
	if *links {
		icon := filepath.Join(base, "assets", "nexus.ico")
		return errors.Join(tray.RebuildDesktopLinks(executable, icon), tray.RebuildStartMenuLinks(executable, icon))
	}
	_ = devices.LoadCatalog(base)
	if *diagnose {
		candidates, err := devices.Discovery(ctx, "usb")
		if err != nil {
			return err
		}
		readings := []devices.Reading{}
		for _, device := range candidates {
			if device.HardwareID == "0C45:FEFE" && device.Model == "F87 Pro V2D" {
				readings = append(readings, devices.Read(ctx, device))
			}
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(readings)
	}
	if *once {
		device, reading := trayReading(ctx, base)
		fmt.Fprintln(out, title(device), levelText(reading.Level), power(reading), reading.Source, reading.Error)
		if !reading.OK() {
			return errors.New(reading.Error)
		}
		return nil
	}
	version := currentVersion(base)
	if *background {
		return runTray(ctx, base, executable, version)
	}
	return runPanel(ctx, base, executable, version, *keepWarm, *updates || *checkUpdates)
}

func Run(ctx context.Context, args []string, out io.Writer) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	base := filepath.Dir(executable)
	if filepath.Base(base) == "native" {
		base = filepath.Dir(base)
	}
	err = command(ctx, base, executable, args, out)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		logFailure(base, err)
		if len(args) == 0 || (len(args) == 1 && (args[0] == "--keep-warm" || args[0] == "--updates")) {
			reportError(err)
		}
	}
	return err
}
