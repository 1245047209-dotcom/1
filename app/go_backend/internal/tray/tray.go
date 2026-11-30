// Package tray owns the Windows notification-area icon and its event loop.
package tray

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"time"
)

// Options binds the notification-area UI to the application backend.
type Options struct {
	Identity           string
	Title              string
	IconPath           string
	Interval           time.Duration
	Refresh            func(context.Context) (Snapshot, error)
	OpenPanel          func()
	CheckUpdate        func(context.Context) (string, error)
	OpenUpdate         func()
	MarkUpdateNotified func(string)
	LoadInterval       func() time.Duration
	SetInterval        func(time.Duration) error
	Log                func(error)
}

// Snapshot is the currently displayed reading. A charging device may have no level.
type Snapshot struct {
	Tooltip         string
	Device          string
	Level           *int
	Charging        bool
	LowBatteryAlert bool
}

type refreshPeriod struct {
	duration time.Duration
	label    string
}

var periods = []refreshPeriod{
	{30 * time.Second, "30 秒"},
	{time.Minute, "1 分钟"},
	{2 * time.Minute, "2 分钟"},
	{5 * time.Minute, "5 分钟"},
	{10 * time.Minute, "10 分钟"},
	{30 * time.Minute, "30 分钟"},
}

func normalInterval(interval time.Duration) time.Duration {
	if interval < periods[0].duration || interval > periods[len(periods)-1].duration {
		return time.Minute
	}
	return interval
}

func names(identity string) (class, mutex string) {
	identity = filepath.Clean(identity)
	if resolved, err := filepath.Abs(identity); err == nil {
		identity = resolved
	}
	if resolved, err := filepath.EvalSymlinks(identity); err == nil {
		identity = resolved
	}
	digest := sha256.Sum256([]byte(strings.ToLower(identity)))
	class = "NexusGoTray_" + hex.EncodeToString(digest[:12])
	return class, "Local\\" + class
}
