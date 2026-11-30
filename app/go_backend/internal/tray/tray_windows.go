package tray

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	wmDestroy      = 0x0002
	wmClose        = 0x0010
	wmTimer        = 0x0113
	wmKeySelect    = 0x0401
	wmLeftUp       = 0x0202
	wmLeftDouble   = 0x0203
	wmRightUp      = 0x0205
	wmBalloonClick = 0x0405

	msgCallback    = 0x8001
	msgRefreshed   = 0x8002
	msgUpdateReady = 0x8003
	msgReload      = 0x8004
	msgNotify      = 0x8005

	nimAdd               = 0
	nimModify            = 1
	nimDelete            = 2
	nifMessage           = 1
	nifIcon              = 2
	nifTip               = 4
	nifInfo              = 0x10
	niifInfo             = 1
	niifWarning          = 2
	niifRespectQuietTime = 0x80

	commandOpen     = 1
	commandRefresh  = 2
	commandUpdates  = 3
	commandQuit     = 4
	commandInterval = 20
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	user32             = syscall.NewLazyDLL("user32.dll")
	shell32            = syscall.NewLazyDLL("shell32.dll")
	getModule          = kernel32.NewProc("GetModuleHandleW")
	createMutex        = kernel32.NewProc("CreateMutexW")
	setLastError       = kernel32.NewProc("SetLastError")
	registerClass      = user32.NewProc("RegisterClassExW")
	unregisterClass    = user32.NewProc("UnregisterClassW")
	registerMessage    = user32.NewProc("RegisterWindowMessageW")
	createWindow       = user32.NewProc("CreateWindowExW")
	findWindow         = user32.NewProc("FindWindowW")
	defaultWindow      = user32.NewProc("DefWindowProcW")
	destroyWindow      = user32.NewProc("DestroyWindow")
	postMessage        = user32.NewProc("PostMessageW")
	sendMessageTimeout = user32.NewProc("SendMessageTimeoutW")
	getMessage         = user32.NewProc("GetMessageW")
	postQuit           = user32.NewProc("PostQuitMessage")
	translateMessage   = user32.NewProc("TranslateMessage")
	dispatchMessage    = user32.NewProc("DispatchMessageW")
	setTimer           = user32.NewProc("SetTimer")
	killTimer          = user32.NewProc("KillTimer")
	createMenu         = user32.NewProc("CreatePopupMenu")
	appendMenu         = user32.NewProc("AppendMenuW")
	destroyMenu        = user32.NewProc("DestroyMenu")
	getCursor          = user32.NewProc("GetCursorPos")
	trackMenu          = user32.NewProc("TrackPopupMenu")
	setForeground      = user32.NewProc("SetForegroundWindow")
	loadImage          = user32.NewProc("LoadImageW")
	loadIcon           = user32.NewProc("LoadIconW")
	destroyIcon        = user32.NewProc("DestroyIcon")
	createIcon         = user32.NewProc("CreateIcon")
	notifyIcon         = shell32.NewProc("Shell_NotifyIconW")
)

type windowClass struct {
	Size, Style                                                        uint32
	Procedure                                                          uintptr
	ClassExtra, WindowExtra                                            int32
	Instance, Icon, Cursor, Background, MenuName, ClassName, SmallIcon uintptr
}

type point struct {
	X, Y int32
}

type message struct {
	Window  uintptr
	ID      uint32
	WP, LP  uintptr
	Time    uint32
	Point   point
	Private uint32
}

type iconData struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Timeout             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	BalloonIcon         uintptr
}

func wide(s string) *uint16 {
	value, _ := syscall.UTF16PtrFromString(s)
	return value
}

func copyWide(destination []uint16, value string) {
	const replacement = '\uFFFD'
	units := utf16.Encode([]rune(value))
	if len(units) >= len(destination) {
		units = units[:len(destination)-1]
		if tail := len(units) - 1; tail >= 0 && units[tail] >= 0xD800 && units[tail] <= 0xDBFF {
			units[tail] = replacement
		}
	}
	for index, unit := range units {
		if unit == 0 {
			units[index] = replacement
		}
	}
	copy(destination, units)
}

type refreshResult struct {
	snapshot Snapshot
	err      error
}

type updateResult struct {
	tag string
	err error
}

type runner struct {
	ctx                       context.Context
	options                   Options
	window, instance, taskbar uintptr
	baseIcon                  uintptr
	ownedBaseIcon             bool
	icon                      uintptr
	iconAdded                 bool
	snapshot                  Snapshot
	interval                  time.Duration
	refreshing, updating      bool
	warnedLow                 bool
	warningPath               string
	updateBalloon             bool
	refreshResults            chan refreshResult
	updateResults             chan updateResult
}

// Run waits until the tray quits or the context is canceled.
func Run(ctx context.Context, options Options) error {
	if options.Title == "" {
		options.Title = "Nexus 外设电量中心"
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className, mutexName := names(options.Identity)
	mutexText := wide(mutexName)
	if err := createMutex.Find(); err != nil {
		return err
	}
	setLastError.Call(0)
	handle, _, lastErr := createMutex.Call(0, 0, uintptr(unsafe.Pointer(mutexText)))
	runtime.KeepAlive(mutexText)
	if handle == 0 {
		return fmt.Errorf("创建托盘实例失败: %w", lastErr)
	}
	defer syscall.CloseHandle(syscall.Handle(handle))
	if errors.Is(lastErr, syscall.ERROR_ALREADY_EXISTS) {
		Reload(options.Identity)
		return nil
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := &runner{
		ctx: ctx, options: options, interval: normalInterval(options.Interval),
		refreshResults: make(chan refreshResult, 1), updateResults: make(chan updateResult, 1),
	}
	r.warningPath = alertPath(options.Identity)
	r.warnedLow = loadWarning(r.warningPath)
	if err := r.initialize(className); err != nil {
		return err
	}
	defer r.cleanup(className)
	r.applyIcon()
	r.setPeriod(r.interval)
	r.startRefresh()
	r.startUpdate()
	window := r.window
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		select {
		case <-ctx.Done():
			postMessage.Call(window, wmClose, 0, 0)
		case <-stopped:
		}
	}()

	var msg message
	for {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) == -1 {
			return fmt.Errorf("托盘消息循环失败: %w", err)
		}
		if result == 0 {
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (r *runner) initialize(name string) error {
	r.instance, _, _ = getModule.Call(0)
	taskbarName := wide("TaskbarCreated")
	r.taskbar, _, _ = registerMessage.Call(uintptr(unsafe.Pointer(taskbarName)))
	runtime.KeepAlive(taskbarName)
	if r.options.IconPath != "" {
		iconName := wide(r.options.IconPath)
		r.baseIcon, _, _ = loadImage.Call(0, uintptr(unsafe.Pointer(iconName)), 1, 0, 0, 0x50)
		runtime.KeepAlive(iconName)
		r.ownedBaseIcon = r.baseIcon != 0
	}
	if r.baseIcon == 0 {
		r.baseIcon, _, _ = loadIcon.Call(0, 32512)
	}
	classText, titleText := wide(name), wide(r.options.Title)
	class := windowClass{
		Procedure: syscall.NewCallback(r.procedure), Instance: r.instance,
		Icon: r.baseIcon, SmallIcon: r.baseIcon, ClassName: uintptr(unsafe.Pointer(classText)),
	}
	class.Size = uint32(unsafe.Sizeof(class))
	atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		r.releaseIcons()
		return fmt.Errorf("注册托盘窗口失败: %w", err)
	}
	r.window, _, err = createWindow.Call(0, uintptr(unsafe.Pointer(classText)), uintptr(unsafe.Pointer(titleText)),
		0, 0, 0, 0, 0, 0, 0, r.instance, 0)
	runtime.KeepAlive(classText)
	runtime.KeepAlive(titleText)
	if r.window == 0 {
		r.cleanup(name)
		return fmt.Errorf("创建托盘窗口失败: %w", err)
	}
	return nil
}

func (r *runner) data() iconData {
	data := iconData{Window: r.window, ID: 1, Callback: msgCallback}
	data.Size = uint32(unsafe.Sizeof(data))
	return data
}

func (r *runner) applyIcon() {
	data := r.data()
	data.Flags = nifMessage | nifIcon | nifTip
	data.Icon = r.icon
	if data.Icon == 0 {
		data.Icon = r.baseIcon
	}
	tooltip := r.snapshot.Tooltip
	if tooltip == "" {
		tooltip = r.options.Title
	}
	copyWide(data.Tip[:], tooltip)
	action := uintptr(nimAdd)
	if r.iconAdded {
		action = nimModify
	}
	ok, _, _ := notifyIcon.Call(action, uintptr(unsafe.Pointer(&data)))
	if ok == 0 && action == nimModify {
		ok, _, _ = notifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&data)))
	}
	r.iconAdded = ok != 0
}

func (r *runner) showBalloon(title, body string, flags uint32) bool {
	if !r.iconAdded {
		r.applyIcon()
	}
	data := r.data()
	data.Flags, data.InfoFlags = nifInfo, flags|niifRespectQuietTime
	copyWide(data.InfoTitle[:], title)
	copyWide(data.Info[:], body)
	ok, _, _ := notifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&data)))
	return ok != 0
}

func (r *runner) notifyLow(level int, preview bool) bool {
	if level < 0 || level >= 10 {
		return false
	}
	r.updateBalloon = false
	if preview {
		return r.showBalloon("外设电量中心 · 测试通知", "这是测试通知，模拟键盘电量 9%。", niifWarning)
	}
	device := r.snapshot.Device
	if device == "" {
		device = "键盘"
	}
	return r.showBalloon("外设电量中心 · 低电量提醒",
		fmt.Sprintf("%s 电量仅剩 %d%%，请及时充电。", device, level), niifWarning)
}

func (r *runner) updateWarning(warned bool, level *int) {
	if r.warnedLow == warned {
		return
	}
	r.warnedLow = warned
	r.log(storeWarning(r.warningPath, warned, level))
}

func (r *runner) applySnapshot(snapshot Snapshot) {
	r.snapshot = snapshot
	if r.icon != 0 {
		destroyIcon.Call(r.icon)
	}
	r.icon = batteryIcon(r.instance, snapshot.Level, snapshot.Charging)
	r.applyIcon()
	if snapshot.Charging || (snapshot.Level != nil && *snapshot.Level >= 15) {
		r.updateWarning(false, nil)
	}
	if snapshot.LowBatteryAlert && !snapshot.Charging && snapshot.Level != nil && !r.warnedLow &&
		r.notifyLow(*snapshot.Level, false) {
		r.updateWarning(true, snapshot.Level)
	}
}

func (r *runner) startRefresh() {
	if r.refreshing || r.options.Refresh == nil {
		return
	}
	r.refreshing = true
	window := r.window
	go func() {
		snapshot, err := r.options.Refresh(r.ctx)
		select {
		case <-r.ctx.Done():
		case r.refreshResults <- refreshResult{snapshot, err}:
			postMessage.Call(window, msgRefreshed, 0, 0)
		}
	}()
}

func (r *runner) startUpdate() {
	if r.updating || r.options.CheckUpdate == nil {
		return
	}
	r.updating = true
	window := r.window
	go func() {
		tag, err := r.options.CheckUpdate(r.ctx)
		select {
		case <-r.ctx.Done():
		case r.updateResults <- updateResult{tag, err}:
			postMessage.Call(window, msgUpdateReady, 0, 0)
		}
	}()
}

func (r *runner) setPeriod(period time.Duration) {
	r.interval = normalInterval(period)
	killTimer.Call(r.window, 1)
	if value, _, err := setTimer.Call(r.window, 1, uintptr(r.interval/time.Millisecond), 0); value == 0 {
		r.log(fmt.Errorf("设置托盘刷新间隔失败: %w", err))
	}
}

func (r *runner) reload() {
	if r.options.LoadInterval == nil {
		return
	}
	interval := normalInterval(r.options.LoadInterval())
	if interval != r.interval {
		r.setPeriod(interval)
	}
}

func invoke(fn func()) {
	if fn != nil {
		go fn()
	}
}

func (r *runner) log(err error) {
	if err != nil && r.options.Log != nil {
		r.options.Log(err)
	}
}

func (r *runner) menu() {
	menu, _, _ := createMenu.Call()
	if menu == 0 {
		invoke(r.options.OpenPanel)
		return
	}
	defer destroyMenu.Call(menu)
	appendItem(menu, 0, commandOpen, "打开外设电量中心")
	appendItem(menu, 0, commandRefresh, "立即刷新")
	if r.options.OpenUpdate != nil {
		appendItem(menu, 0, commandUpdates, "检查更新")
	}
	if r.options.SetInterval != nil {
		submenu, _, _ := createMenu.Call()
		if submenu != 0 {
			for index, period := range periods {
				flags := uintptr(0)
				if period.duration == r.interval {
					flags = 0x8
				}
				appendItem(submenu, flags, uintptr(commandInterval+index), period.label)
			}
			if !appendItem(menu, 0x10, submenu, "刷新间隔") {
				destroyMenu.Call(submenu)
			}
		}
	}
	appendMenu.Call(menu, 0x800, 0, 0)
	appendItem(menu, 0, commandQuit, "退出托盘")
	var cursor point
	getCursor.Call(uintptr(unsafe.Pointer(&cursor)))
	setForeground.Call(r.window)
	command, _, _ := trackMenu.Call(menu, 0x100|0x2, uintptr(cursor.X), uintptr(cursor.Y), 0, r.window, 0)
	postMessage.Call(r.window, 0, 0, 0)
	switch command {
	case commandOpen:
		invoke(r.options.OpenPanel)
	case commandRefresh:
		r.startRefresh()
	case commandUpdates:
		invoke(r.options.OpenUpdate)
	case commandQuit:
		postMessage.Call(r.window, wmClose, 0, 0)
	default:
		if r.options.SetInterval != nil && command >= commandInterval && command < uintptr(commandInterval+len(periods)) {
			period := periods[command-commandInterval].duration
			if err := r.options.SetInterval(period); err != nil {
				r.log(err)
				return
			}
			r.setPeriod(period)
		}
	}
}

func appendItem(menu, flags, id uintptr, text string) bool {
	itemText := wide(text)
	ok, _, _ := appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(itemText)))
	runtime.KeepAlive(itemText)
	return ok != 0
}

func (r *runner) procedure(window uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case msgCallback:
		switch lp & 0xFFFF {
		case wmLeftUp, wmKeySelect:
			r.startRefresh()
		case wmLeftDouble:
			invoke(r.options.OpenPanel)
		case wmRightUp:
			r.menu()
		case wmBalloonClick:
			if r.updateBalloon && r.options.OpenUpdate != nil {
				invoke(r.options.OpenUpdate)
			} else {
				invoke(r.options.OpenPanel)
			}
			r.updateBalloon = false
		}
		return 0
	case msgRefreshed:
		select {
		case result := <-r.refreshResults:
			r.refreshing = false
			r.log(result.err)
			r.applySnapshot(result.snapshot)
		default:
		}
		return 0
	case msgUpdateReady:
		select {
		case result := <-r.updateResults:
			r.updating = false
			r.log(result.err)
			if result.tag != "" && result.err == nil {
				r.updateBalloon = r.showBalloon("Nexus 发现新版本 "+result.tag, "点击查看更新说明。", niifInfo)
				if r.updateBalloon && r.options.MarkUpdateNotified != nil {
					go r.options.MarkUpdateNotified(result.tag)
				}
			}
		default:
		}
		return 0
	case msgReload:
		r.reload()
		return 0
	case msgNotify:
		preview := lp != 0
		if !preview && (r.warnedLow || !r.snapshot.LowBatteryAlert || r.snapshot.Charging) {
			return 0
		}
		level := int(wp)
		if r.notifyLow(level, preview) {
			if !preview {
				r.updateWarning(true, &level)
			}
			return 1
		}
		return 0
	case wmTimer:
		r.reload()
		r.startRefresh()
		r.startUpdate()
		return 0
	case wmClose:
		destroyWindow.Call(window)
		return 0
	case wmDestroy:
		r.removeIcon(window)
		r.window = 0
		postQuit.Call(0)
		return 0
	}
	if r.taskbar != 0 && uintptr(msg) == r.taskbar {
		r.iconAdded = false
		r.applyIcon()
		return 0
	}
	result, _, _ := defaultWindow.Call(window, uintptr(msg), wp, lp)
	return result
}

func (r *runner) removeIcon(window uintptr) {
	if r.iconAdded {
		data := r.data()
		data.Window = window
		notifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
		r.iconAdded = false
	}
}

func (r *runner) releaseIcons() {
	if r.icon != 0 {
		destroyIcon.Call(r.icon)
	}
	if r.ownedBaseIcon {
		destroyIcon.Call(r.baseIcon)
	}
}

func (r *runner) cleanup(className string) {
	r.removeIcon(r.window)
	if r.window != 0 {
		destroyWindow.Call(r.window)
	}
	class := wide(className)
	unregisterClass.Call(uintptr(unsafe.Pointer(class)), r.instance)
	runtime.KeepAlive(class)
	r.releaseIcons()
}

func find(identity string) uintptr {
	name, _ := names(identity)
	text := wide(name)
	window, _, _ := findWindow.Call(uintptr(unsafe.Pointer(text)), 0)
	runtime.KeepAlive(text)
	return window
}

// Running reports whether this installation has a tray notification window.
func Running(identity string) bool { return find(identity) != 0 }

func post(identity string, message uintptr) bool {
	window := find(identity)
	if window == 0 {
		return false
	}
	ok, _, _ := postMessage.Call(window, message, 0, 0)
	return ok != 0
}

// Reload asks the tray to reload the refresh interval.
func Reload(identity string) bool { return post(identity, msgReload) }

// RequestQuit asks the tray to close gracefully.
func RequestQuit(identity string) bool { return post(identity, wmClose) }

// NotifyLowBattery submits a low-battery notification through the running tray.
func NotifyLowBattery(identity string, level int, preview bool) bool {
	if level < 0 || level >= 10 {
		return false
	}
	window := find(identity)
	if window == 0 {
		return false
	}
	var flag, result uintptr
	if preview {
		flag = 1
	}
	ok, _, _ := sendMessageTimeout.Call(window, msgNotify, uintptr(level), flag, 3, 1500, uintptr(unsafe.Pointer(&result)))
	return ok != 0 && result != 0
}
