package tray

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"
)

func TestWin32Structures(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("ABI sizes below are for Windows x64")
	}
	for _, item := range []struct {
		name          string
		got, expected uintptr
	}{
		{"WNDCLASSEXW", unsafe.Sizeof(windowClass{}), 80},
		{"MSG", unsafe.Sizeof(message{}), 48},
		{"NOTIFYICONDATAW", unsafe.Sizeof(iconData{}), 976},
		{"NOTIFYICONDATAW.szTip", unsafe.Offsetof(iconData{}.Tip), 40},
		{"NOTIFYICONDATAW.guidItem", unsafe.Offsetof(iconData{}.GUID), 952},
	} {
		if item.got != item.expected {
			t.Errorf("%s: got %d, want %d", item.name, item.got, item.expected)
		}
	}
	r := &runner{}
	if address := syscall.NewCallback(r.procedure); address == 0 {
		t.Fatal("unable to allocate tray event callback")
	}
}

func TestIconColorAndUTF16(t *testing.T) {
	for _, sample := range []struct {
		level int
		pixel []byte
	}{
		{0, []byte{107, 107, 255, 255}},
		{30, []byte{81, 196, 245, 255}},
		{100, []byte{138, 220, 93, 255}},
	} {
		t.Run(fmt.Sprint(sample.level), func(t *testing.T) {
			mask, colors := renderBatteryIcon(&sample.level, false)
			if len(mask) != 128 || len(colors) != 4096 || mask[0] != 255 || !bytes.Contains(colors, sample.pixel) {
				t.Fatal("battery badge is missing color glyph or transparent margin")
			}
		})
	}
	var title [3]uint16
	copyWide(title[:], "中😀")
	if want := utf16.Encode([]rune("中�")); title[0] != want[0] || title[1] != want[1] || title[2] != 0 {
		t.Fatalf("unexpected truncated UTF-16: %#v", title)
	}
}

func TestShellLinkInTemporaryDirectory(t *testing.T) {
	target, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	path := filepath.Join(temp, "Nexus 电量托盘.lnk")
	for _, args := range []string{"--tray", "--updates"} {
		if err := createShortcut(path, target, args, temp, "Nexus", ""); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) < 76 || !bytes.Equal(data[:4], []byte{76, 0, 0, 0}) {
			t.Fatal("invalid Windows Shell Link header")
		}
		units, err := syscall.UTF16FromString(args)
		if err != nil {
			t.Fatal(err)
		}
		var encoded []byte
		for _, unit := range units[:len(units)-1] {
			encoded = append(encoded, byte(unit), byte(unit>>8))
		}
		if !bytes.Contains(data, encoded) {
			t.Fatalf("shortcut lacks updated arguments %q", args)
		}
	}
}

func TestInstanceNamesAndInterval(t *testing.T) {
	dir := t.TempDir()
	class, mutex := names(dir)
	same, _ := names(dir + `\.`)
	other, _ := names(filepath.Join(dir, "another"))
	if class != same || class == other || mutex != `Local\`+class {
		t.Fatalf("unexpected tray instance names: %q %q %q %q", class, same, other, mutex)
	}
	if normalInterval(-time.Second) != time.Minute || normalInterval(30*time.Second) != 30*time.Second {
		t.Fatal("invalid tray polling defaults")
	}
}

func TestWarningStateCompatibility(t *testing.T) {
	path := alertPath(t.TempDir())
	if loadWarning(path) {
		t.Fatal("missing history should not suppress alerts")
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"notified":true,"token":null,"low_level":8}`), 0600); err != nil {
		t.Fatal(err)
	}
	if !loadWarning(path) {
		t.Fatal("the prior alert state should carry over")
	}
	if err := storeWarning(path, false, nil); err != nil {
		t.Fatal(err)
	}
	if loadWarning(path) {
		t.Fatal("rearmed alert should remain available after restart")
	}
}

func TestHiddenWindowIPCWithoutNotificationIcon(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	identity := t.TempDir()
	name, _ := names(identity)
	reloads := 0
	r := &runner{options: Options{
		Title: "Nexus hidden test",
		LoadInterval: func() time.Duration {
			reloads++
			return time.Minute
		},
	}, interval: time.Minute}
	if err := r.initialize(name); err != nil {
		t.Fatal(err)
	}
	defer r.cleanup(name)
	if !Running(identity) || !Reload(identity) || !RequestQuit(identity) {
		t.Fatal("cannot find and message the isolated tray window")
	}
	var message message
	for {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(result) < 0 {
			t.Fatal(err)
		}
		if result == 0 {
			break
		}
		dispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
	}
	if reloads != 1 || Running(identity) || r.iconAdded {
		t.Fatalf("hidden tray state after quit: reloads=%d, exists=%v, icon=%v", reloads, Running(identity), r.iconAdded)
	}
}
