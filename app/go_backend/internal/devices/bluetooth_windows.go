package devices

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"nexus.local/backend/internal/beats"
)

var (
	bthDLL          = systemDLL("bthprops.cpl")
	findFirstBth    = bthDLL.NewProc("BluetoothFindFirstDevice")
	findNextBth     = bthDLL.NewProc("BluetoothFindNextDevice")
	closeBthFind    = bthDLL.NewProc("BluetoothFindDeviceClose")
	bthRoot         = regexp.MustCompile(`(?i)^BTH(?:LE|ENUM)\\DEV_([0-9A-F]{12})\\`)
	bthService      = regexp.MustCompile(`(?i)[&_ ]([0-9A-F]{12})(?:_C[0-9A-F]+|\\)`)
	bthNameSuffix   = regexp.MustCompile(`(?i)\s*(?:hands-free(?: ag audio)?|headset|stereo)\s*$`)
	bthBatteryKey   = propertyKey{guid{0x104EA319, 0x6EE2, 0x4701, [8]byte{0xBD, 0x47, 0x8D, 0xDB, 0xF4, 0x25, 0xBB, 0xE5}}, 2}
	aepConnectedKey = propertyKey{guid{0xA35996AB, 0x11CF, 0x4935, [8]byte{0x8B, 0x61, 0xA6, 0x76, 0x10, 0x81, 0xEC, 0xDF}}, 7}
	batteryLifeKey  = propertyKey{guid{0x49CD1F76, 0x5626, 0x4B17, [8]byte{0xA4, 0xE8, 0x18, 0xB4, 0xAA, 0x1A, 0x22, 0x13}}, 10}
)

type bthSearchParams struct {
	size                                                   uint32
	authenticated, remembered, unknown, connected, inquiry uint32
	timeout                                                byte
	radio                                                  syscall.Handle
}

type bthDeviceInfo struct {
	size                                 uint32
	address                              uint64
	class                                uint32
	connected, remembered, authenticated uint32
	lastSeen, lastUsed                   [8]uint16
	name                                 [248]uint16
}

type bluetoothRecord struct {
	name, manufacturer string
	connected          *bool
	levels             map[int]bool
	systemLevels       map[int]bool
	lowEnergy          bool
}

var btCache struct {
	sync.Mutex
	at      time.Time
	devices []Device
}

func listBth(ctx context.Context, fresh bool) ([]Device, error) {
	btCache.Lock()
	defer btCache.Unlock()
	if !fresh && !btCache.at.IsZero() && time.Since(btCache.at) < 8*time.Second {
		return btCache.devices, nil
	}
	records := make(map[string]bluetoothRecord)
	classicErr := addClassicBluetooth(ctx, records)
	err := addPnPBluetooth(ctx, records)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if classicErr != nil && err != nil {
		return nil, errors.Join(classicErr, err)
	}
	inspectKnownBluetoothLE(ctx, records)
	result := make([]Device, 0, len(records))
	for address, record := range records {
		instance := `BT\` + address
		printable := fmt.Sprintf("%s:%s:%s:%s:%s:%s", address[:2], address[2:4], address[4:6], address[6:8], address[8:10], address[10:12])
		name := record.name
		if name == "" {
			name = "未命名蓝牙设备"
		}
		maker := record.manufacturer
		if maker == "" || maker == "Microsoft" {
			maker = "未提供"
		}
		device := Device{
			ID: stableID(instance), InstanceID: instance, HardwareID: printable, Address: printable,
			Model: name, Manufacturer: maker, Transport: "bluetooth", Wireless: true,
			Description: "Windows 已配对蓝牙设备", Category: bluetoothCategory(name), Connected: record.connected,
		}
		if isStudioBuds(name) {
			device.ProductImage = "assets/optimized/beats-crop.png"
			device.BatterySupported = true
		}
		levels := record.systemLevels
		if len(levels) == 0 {
			levels = record.levels
		}
		if record.connected != nil && *record.connected && len(levels) == 1 {
			for level := range levels {
				device.Battery = intPointer(level)
			}
		}
		device.BatterySupported = device.BatterySupported || device.Battery != nil
		result = append(result, device)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		aOnline, bOnline := a.Connected != nil && *a.Connected, b.Connected != nil && *b.Connected
		if aOnline != bOnline {
			return aOnline
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.InstanceID < b.InstanceID
	})
	btCache.devices, btCache.at = result, time.Now()
	return result, nil
}

func bluetoothCategory(name string) string {
	lower := strings.ToLower(name)
	for _, candidate := range []struct{ text, category string }{
		{"keyboard", "键盘"}, {"键盘", "键盘"}, {"f87", "键盘"},
		{"headphone", "音频"}, {"headset", "音频"}, {"airpods", "音频"}, {"buds", "音频"}, {"耳机", "音频"}, {"wh-", "音频"},
		{"mouse", "鼠标"}, {"鼠标", "鼠标"},
	} {
		if strings.Contains(lower, candidate.text) {
			return candidate.category
		}
	}
	return "蓝牙外设"
}

func isStudioBuds(name string) bool {
	return strings.HasSuffix(strings.Join(strings.Fields(strings.ToLower(name)), " "), "beats studio buds")
}

func addClassicBluetooth(ctx context.Context, rows map[string]bluetoothRecord) error {
	if err := findFirstBth.Find(); err != nil {
		return err
	}
	params := bthSearchParams{
		size: uint32(unsafe.Sizeof(bthSearchParams{})), authenticated: 1, remembered: 1, connected: 1,
	}
	info := bthDeviceInfo{size: uint32(unsafe.Sizeof(bthDeviceInfo{}))}
	search, _, err := findFirstBth.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&info)))
	if search == 0 {
		if errors.Is(err, errNoMoreItems) {
			return nil
		}
		return err
	}
	defer closeBthFind.Call(search)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if info.address != 0 && info.address < 1<<48 && (info.authenticated != 0 || info.remembered != 0) {
			address := fmt.Sprintf("%012X", info.address)
			row := rows[address]
			row.connected = boolPointer(info.connected != 0 || row.connected != nil && *row.connected)
			row.name = syscall.UTF16ToString(info.name[:])
			rows[address] = row
		}
		info = bthDeviceInfo{size: uint32(unsafe.Sizeof(bthDeviceInfo{}))}
		ok, _, err := findNextBth.Call(search, uintptr(unsafe.Pointer(&info)))
		if ok == 0 {
			if errors.Is(err, errNoMoreItems) {
				break
			}
			return err
		}
	}
	return nil
}

func addressForNode(instance uint32) (address string, namedRoot bool) {
	for depth := 0; depth < 24 && instance != 0; depth++ {
		id := strings.ToUpper(deviceID(instance))
		if match := bthRoot.FindStringSubmatch(id); match != nil {
			return match[1], depth == 0
		}
		if strings.HasPrefix(id, "BTH") {
			if match := bthService.FindStringSubmatch(id); match != nil {
				return match[1], false
			}
		}
		instance = parentOf(instance)
	}
	return "", false
}

func addPnPBluetooth(ctx context.Context, rows map[string]bluetoothRecord) error {
	collection, _, err := getClassDevs.Call(0, 0, 0, digcfPresent|digcfAllClasses)
	if collection == uintptr(syscall.InvalidHandle) {
		return err
	}
	defer destroyDeviceList.Call(collection)
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		info := devInfo{size: uint32(unsafe.Sizeof(devInfo{}))}
		ok, _, err := enumDevInfo.Call(collection, uintptr(i), uintptr(unsafe.Pointer(&info)))
		if ok == 0 {
			if errors.Is(err, errNoMoreItems) {
				break
			}
			return err
		}
		id := strings.ToUpper(deviceID(info.instance))
		if !strings.HasPrefix(id, "BTH") && !strings.HasPrefix(id, "HID\\") && !strings.HasPrefix(id, "SWD\\") {
			continue
		}
		address, namedRoot := addressForNode(info.instance)
		if address == "" {
			continue
		}
		row := rows[address]
		row.lowEnergy = row.lowEnergy || namedRoot && strings.HasPrefix(id, "BTHLE\\")
		if row.name == "" && namedRoot {
			row.name = deviceString(info.instance, propertyKey{devicePropertyGUID, 14})
			if row.name == "" {
				row.name = deviceString(info.instance, propertyKey{devicePropertyGUID, 2})
			}
			row.name = bthNameSuffix.ReplaceAllString(row.name, "")
			row.manufacturer = deviceString(info.instance, propertyKey{devicePropertyGUID, 13})
		}
		if row.connected == nil && namedRoot {
			var value [1]byte
			if kind, size := deviceProperty(info.instance, aepConnectedKey, value[:]); kind == 0x11 && size == 1 {
				row.connected = boolPointer(value[0] != 0)
			}
		}
		var value [4]byte
		if kind, size := deviceProperty(info.instance, batteryLifeKey, value[:]); kind == 3 && size == 1 && value[0] <= 100 {
			if row.systemLevels == nil {
				row.systemLevels = make(map[int]bool)
			}
			row.systemLevels[int(value[0])] = true
		}
		kind, size := deviceProperty(info.instance, bthBatteryKey, value[:])
		level := -1
		switch {
		case kind == 3 && size == 1:
			level = int(value[0])
		case kind == 7 && size == 4:
			level = int(binary.LittleEndian.Uint32(value[:]))
		}
		if level > 0 && level <= 100 {
			if row.levels == nil {
				row.levels = make(map[int]bool)
			}
			row.levels[level] = true
		}
		rows[address] = row
	}
	return nil
}

func discoverBluetooth(ctx context.Context) ([]Device, error) {
	return listBth(ctx, true)
}

func readBluetooth(ctx context.Context, d Device) Reading {
	result := Reading{Title: d.Label(), Source: "Windows 蓝牙", Status: "未连接", Connected: boolPointer(false)}
	list, err := listBth(ctx, false)
	if err != nil {
		result.Connected, result.Status, result.Error = nil, "设备检查失败", err.Error()
		return result
	}
	for _, current := range list {
		if !strings.EqualFold(current.InstanceID, d.InstanceID) {
			continue
		}
		result.Connected = current.Connected
		if current.Connected == nil {
			result.Status, result.Error = "连接状态未知", "Windows 暂未提供该蓝牙设备的连接状态"
			return result
		}
		if !*current.Connected {
			break
		}
		if isStudioBuds(current.Model) {
			if upgraded, err := readBeats(ctx, current, result); err == nil {
				return upgraded
			}
		}
		if current.Battery == nil {
			result.Status, result.Error = "未上报电量", "Windows 暂未提供该蓝牙设备的电量"
			return result
		}
		result.Level, result.Status, result.Detail = current.Battery, "已连接", "来自 Windows 蓝牙电量上报"
		return result
	}
	result.Error = "蓝牙设备未连接，请开机并在 Windows 中连接后刷新"
	return result
}

func readBeats(ctx context.Context, device Device, result Reading) (Reading, error) {
	request, cancel := context.WithTimeout(ctx, 6500*time.Millisecond)
	defer cancel()
	reading, err := beats.Read(request, device.Address)
	if err != nil {
		return Reading{}, err
	}
	result.Level, result.Source, result.Status, result.Connected = reading.Level, reading.Source, reading.Status, boolPointer(reading.Connected)
	result.Detail, result.Extra = reading.Detail, reading.Extra
	result.Components = make(map[string]Component, len(reading.Components))
	for name, part := range reading.Components {
		result.Components[name] = Component{Level: part.Level, Charging: part.Charging}
	}
	return result, nil
}
