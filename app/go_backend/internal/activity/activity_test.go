package activity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClockCountsOnlyRecentActivity(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	c := newClock(start)
	c.note(start)
	for second := 1; second <= 90; second++ {
		now := start.Add(time.Duration(second) * time.Second)
		got := c.snapshot(now, true)
		if got.Active != (second < 60) || got.ActiveSeconds != float64(min(second, 60)) {
			t.Fatalf("at second %d got %+v", second, got)
		}
	}
	resumedAt := start.Add(91 * time.Second)
	c.note(resumedAt)
	got := c.snapshot(resumedAt.Add(time.Second), true)
	if !got.Active || got.ActiveSeconds != 61 {
		t.Fatalf("activity did not resume: %+v", got)
	}
	afterSleep := c.snapshot(resumedAt.Add(time.Hour), true)
	if afterSleep.Active || afterSleep.ActiveSeconds != 0 || afterSleep.Session == got.Session {
		t.Fatalf("suspend counted as activity: %+v", afterSleep)
	}
}

func TestLegacyHeartbeatFormatAndExpiry(t *testing.T) {
	file := filepath.Join(t.TempDir(), "battery_activity.json")
	data := `{"session":"original-session","active_seconds":32.0,"active":true,"at":1800000000.5,"available":true}`
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_001, 0)
	if got := Read(file, now); got == nil || got.Session != "original-session" || got.ActiveSeconds != 32 || !got.Active {
		t.Fatalf("legacy activity missing: %+v", got)
	}
	if Read(file, now.Add(4*time.Second)) != nil || Read(file, now.Add(-time.Second)) != nil {
		t.Fatal("stale or future heartbeat accepted")
	}
	if err := writeHeartbeat(file, newClock(now).snapshot(now, false)); err != nil {
		t.Fatal(err)
	}
	if Read(file, now) != nil {
		t.Fatal("unavailable hardware reported as idle")
	}
	written, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(written), `"active_seconds":0`) || !strings.Contains(string(written), `"available":false`) {
		t.Fatalf("unexpected record: %s %v", written, err)
	}
}

func TestOnlyReceiverDeviceNameMatches(t *testing.T) {
	if !isTargetName(`\\?\HID#vid_3554&pid_fa09&mi_00`) || isTargetName(`HID#VID_3554&PID_1234`) || isTargetName(`HID#HID_DEVICE_SYSTEM_VHF`) {
		t.Fatal("receiver device identity did not match expected names")
	}
}
