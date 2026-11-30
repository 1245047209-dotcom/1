package devices

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"nexus.local/backend/internal/aula"
)

const (
	compxID       = "3554:FA09"
	aulaWiredID   = "258A:010C"
	sonixF87SID   = "0C45:FEF9"
	sonixV2ID     = "0C45:FEFE"
	g304ID        = "046D:C53F"
	logitechProID = "046D:C539"
)

var genericNames = regexp.MustCompile(`(?i)^(USB (Composite Device|Input Device|复合设备|输入设备)|HID[ -].*|符合 HID.*|HIDI2C.*|.*HID 设备.*|USB Receiver|Wireless Receiver|2[.,]4G( Wireless)?( (Receiver|Device))?)$`)
var wirelessNames = regexp.MustCompile(`(?i)receiver|dongle|wireless|lightspeed|unifying|\bbolt\b|2[.,]4\s*g|接收器|无线`)

type usbCandidate struct {
	device     Device
	interfaces []hidInterface
}

var usbCache struct {
	sync.Mutex
	at    time.Time
	items []usbCandidate
}

func listUSB(ctx context.Context, fresh bool) ([]usbCandidate, error) {
	usbCache.Lock()
	defer usbCache.Unlock()
	if !fresh && !usbCache.at.IsZero() && time.Since(usbCache.at) < 2*time.Second {
		return usbCache.items, nil
	}
	interfaces, err := listHID(ctx)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]hidInterface)
	for _, iface := range interfaces {
		key := strings.ToUpper(iface.rootID)
		grouped[key] = append(grouped[key], iface)
	}
	if nonHID, err := listNonHIDPeripherals(ctx); err == nil {
		for _, peripheral := range nonHID {
			key := strings.ToUpper(peripheral.rootID)
			grouped[key] = append(grouped[key], peripheral)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	items := make([]usbCandidate, 0, len(grouped))
	for _, group := range grouped {
		switch strings.ToLower(deviceString(group[0].root, propertyKey{devicePropertyGUID, 9})) {
		case "bluetooth", "net", "camera", "image", "diskdrive", "volume":
			continue
		}
		items = append(items, usbCandidate{describeUSB(group), group})
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i].device, items[j].device
		if a.Wireless != b.Wireless {
			return a.Wireless
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.InstanceID < b.InstanceID
	})
	usbCache.items, usbCache.at = items, time.Now()
	return items, nil
}

func describeUSB(group []hidInterface) Device {
	first := group[0]
	d := Device{
		ID: stableID(first.rootID), InstanceID: first.rootID, HardwareID: first.hardwareID,
		Category: "USB 外设", Transport: "usb", Manufacturer: "未提供", Model: "未知 USB 外设",
		Description: "系统报告名称 · 接收器存在时，配对外设仍可能未连接",
	}
	names := []string{deviceString(first.root, busDescriptionKey), deviceString(first.root, propertyKey{devicePropertyGUID, 14})}
	for _, iface := range group {
		if iface.path != "" {
			d.Paths = append(d.Paths, iface.path)
		}
		if d.Category == "USB 外设" && iface.category != "" {
			d.Category = iface.category
		}
		if iface.standard {
			d.BatterySupported = true
		}
		if iface.caps.page == 1 {
			switch iface.caps.usage {
			case 2:
				if d.Category != "键盘" {
					d.Category = "鼠标"
				}
			case 6:
				d.Category = "键盘"
			case 4, 5:
				if d.Category == "USB 外设" {
					d.Category = "手柄"
				}
			}
		}
		names = append(names, iface.product)
		if iface.manufacturer != "" && !strings.EqualFold(iface.manufacturer, "Microsoft") && d.Manufacturer == "未提供" {
			d.Manufacturer = iface.manufacturer
		}
	}
	if d.Manufacturer == "未提供" {
		name := deviceString(first.root, propertyKey{devicePropertyGUID, 13})
		if name != "" && !strings.EqualFold(name, "Microsoft") && !strings.Contains(strings.ToLower(name), "standard system") &&
			!strings.Contains(name, "标准系统设备") {
			d.Manufacturer = name
		}
	}
	for _, name := range names {
		if wirelessNames.MatchString(name) {
			d.Wireless = true
		}
		if name != "" && d.Model == "未知 USB 外设" {
			d.Model = name
		}
		if name != "" && !genericNames.MatchString(name) {
			d.Model = name
			break
		}
	}
	for _, name := range names {
		if wirelessNames.MatchString(name) {
			d.Wireless = true
		}
		if strings.Contains(strings.ToLower(name), "aula") || strings.EqualFold(d.Manufacturer, "aula") {
			if configured, err := SetModel(d, name, 0); err == nil {
				d = configured
				break
			}
		}
	}
	switch d.HardwareID {
	case compxID:
		if !strings.EqualFold(d.Manufacturer, "AULA") || matchNamePending(d.Model) {
			d.Model = "2.4G 接收器（型号待确认）"
		}
		d.Manufacturer, d.Category, d.Wireless = "AULA", "键盘", true
	case sonixV2ID, sonixF87SID:
		d.Wireless = true
		for _, name := range names {
			if model, err := SetModel(d, name, 0); err == nil {
				d = model
				break
			}
		}
	case g304ID:
		d.Model, d.Manufacturer, d.Category, d.Wireless, d.BatterySupported = "G304 / G305", "Logitech", "鼠标", true, true
		d.ProductImage = "assets/logitech-g304-black.png"
	case logitechProID:
		d.Model, d.Manufacturer, d.Category, d.Wireless, d.BatterySupported = "PRO WIRELESS", "Logitech", "鼠标", true, true
		d.ProductImage = "assets/logitech-pro-wireless.png"
	case "1532:00A5", "1532:00A6":
		d.BatterySupported = true
	}
	return d
}

func matchNamePending(name string) bool {
	_, ok := matchCatalog(name)
	return !ok
}

func discoverUSB(ctx context.Context) ([]Device, error) {
	candidates, err := listUSB(ctx, true)
	if err != nil {
		return nil, err
	}
	devices := make([]Device, 0, len(candidates))
	for _, candidate := range candidates {
		d := candidate.device
		if d.HardwareID == compxID || d.HardwareID == aulaWiredID {
			for _, iface := range candidate.interfaces {
				if model, ok := identifyAula(ctx, iface); ok {
					if configured, err := SetModel(d, model.Name, 0); err == nil {
						d = configured
					}
					break
				}
			}
		}
		devices = append(devices, d)
	}
	return devices, ctx.Err()
}

func readUSB(ctx context.Context, saved Device) Reading {
	result := Reading{Title: saved.Label(), Status: "未连接", Connected: boolPointer(false)}
	candidates, err := listUSB(ctx, false)
	if err != nil {
		result.Connected, result.Status, result.Error = nil, "设备检查失败", err.Error()
		return result
	}
	for _, candidate := range candidates {
		if !strings.EqualFold(candidate.device.HardwareID, saved.HardwareID) ||
			(saved.ID != DefaultID && !strings.EqualFold(candidate.device.InstanceID, saved.InstanceID)) {
			continue
		}
		result = readCandidate(ctx, candidate, saved)
		if result.OK() || saved.ID != DefaultID {
			return result
		}
	}
	if result.Error == "" {
		result.Error = "USB 外设或接收器未连接，请插入后刷新"
	}
	return result
}

func readCandidate(ctx context.Context, candidate usbCandidate, saved Device) Reading {
	r := Reading{Title: saved.Label(), Status: "未上报电量", Connected: boolPointer(true)}
	id := candidate.device.HardwareID
	r.Error = "当前硬件未提供受支持的电量"
	for _, iface := range candidate.interfaces {
		if err := ctx.Err(); err != nil {
			r.Error = err.Error()
			return r
		}
		var reading Reading
		var handled bool
		switch id {
		case compxID:
			if isCompx(iface) {
				reading, handled = readCompx(ctx, iface, saved, r), true
			}
		case sonixV2ID, sonixF87SID:
			name := compactName(saved.Model)
			if id == sonixV2ID && compactName(candidate.device.Model) == "f87prov2d" {
				name = "f87prov2d"
			}
			if iface.vid == 0x0C45 && (id == sonixV2ID && name == "f87prov2d" && iface.caps.page >= 0xFF00 ||
				(id == sonixV2ID && name == "f87prov2" || id == sonixF87SID && name == "f87s") && iface.caps.page == 0xFF60 && iface.caps.usage == 0x61) &&
				iface.caps.input >= 10 && iface.caps.input <= 1025 && iface.caps.output >= 10 && iface.caps.output <= 1025 {
				reading, handled = readSonix(ctx, iface, id, name, r), true
			}
		case g304ID, logitechProID:
			if iface.vid == 0x046D && iface.caps.page == 0xFF00 && iface.caps.input == 20 && iface.caps.output == 20 &&
				(id == g304ID && iface.pid == 0xC53F && (iface.caps.usage == 1 || iface.caps.usage == 2) ||
					id == logitechProID && iface.pid == 0xC539 && iface.caps.usage == 2) {
				reading, handled = readLogitech(ctx, iface, id, r), true
			}
		case "1532:00A5", "1532:00A6":
			if iface.vid == 0x1532 && (iface.pid == 0x00A5 || iface.pid == 0x00A6) && iface.caps.feature == 91 {
				reading, handled = readRazer(ctx, iface, r), true
			}
		}
		if handled {
			if reading.OK() {
				return reading
			}
			r = reading
		}
		if iface.standard {
			err := withHID(ctx, iface, false, func(dev *hidDevice) (err error) {
				r.Level, err = dev.standardLevel()
				return err
			})
			if err == nil {
				r.Status, r.Detail, r.Source, r.Error = "供电状态未上报", "来自标准 HID 电量字段", "标准 HID 电量", ""
				return r
			}
		}
	}
	return r
}

func isCompx(iface hidInterface) bool {
	return iface.vid == 0x3554 && iface.pid == 0xFA09 && iface.caps.page == 0xFF02 &&
		iface.caps.usage == 2 && iface.caps.input == 20 && iface.caps.output == 20
}

type identityEntry struct {
	at    time.Time
	model catalogModel
	ok    bool
}

var aulaIdentity = struct {
	sync.Mutex
	entries map[string]identityEntry
}{entries: make(map[string]identityEntry)}

func identifyAula(ctx context.Context, iface hidInterface) (catalogModel, bool) {
	wired := iface.vid == 0x258A && iface.pid == 0x010C && iface.caps.page == 0xFF00 && iface.caps.usage == 1 && iface.caps.feature == 520
	if !wired && !isCompx(iface) {
		return catalogModel{}, false
	}
	key := strings.ToLower(iface.path)
	aulaIdentity.Lock()
	entry, cached := aulaIdentity.entries[key]
	aulaIdentity.Unlock()
	ttl := 15 * time.Second
	if entry.ok {
		ttl = time.Minute
	}
	if cached && time.Since(entry.at) < ttl {
		return entry.model, entry.ok
	}
	var signature []byte
	_ = withHID(ctx, iface, true, func(dev *hidDevice) error {
		if !wired {
			var err error
			signature, err = queryCompx(ctx, dev, 0x05, 6)
			return err
		}
		req := make([]byte, 520)
		copy(req, []byte{0x06, 0x82, 1, 0, 1, 0, 6, 0})
		if err := dev.sendFeature(req); err != nil {
			return err
		}
		time.Sleep(40 * time.Millisecond)
		report, err := dev.feature(6)
		if err == nil && len(report) == len(req) && bytes.Equal(report[:8], req[:8]) {
			signature = report[8:14]
		}
		return err
	})
	model, ok := catalogSignature(hex.EncodeToString(signature))
	if len(signature) == 0 {
		ok = false
	}
	if ctx.Err() == nil {
		aulaIdentity.Lock()
		aulaIdentity.entries[key] = identityEntry{time.Now(), model, ok}
		aulaIdentity.Unlock()
	}
	return model, ok
}

func queryCompx(ctx context.Context, dev *hidDevice, command byte, size int) ([]byte, error) {
	if command != 0x05 && command != 0x4A {
		return nil, errors.New("只允许型号和电量查询")
	}
	request := make([]byte, 20)
	request[0], request[1], request[2] = 0x13, command, 1
	request[19] = checksum(request[:19])
	for range 2 {
		if err := dev.drain(ctx); err != nil {
			return nil, err
		}
		if err := dev.send(request, true); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(550 * time.Millisecond)
		for remaining := time.Until(deadline); remaining > 0; remaining = time.Until(deadline) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			report, err := dev.receive(min(remaining, 120*time.Millisecond))
			if err != nil {
				return nil, err
			}
			if payload := compxPayload(report, command, size); payload != nil {
				return payload, nil
			}
		}
	}
	return nil, aula.ErrNoReport
}

func compxPayload(report []byte, command byte, size int) []byte {
	if size < 1 || size > 14 || len(report) != 20 || report[0] != 0x13 || report[1] != command ||
		report[2] != 1 || report[3] != 0 || int(report[4]) < size || report[4] > 14 ||
		report[19] != checksum(report[:19]) {
		return nil
	}
	return report[5 : 5+size]
}

func checksum(report []byte) byte {
	var total byte
	for _, value := range report {
		total += value
	}
	return total
}

func readCompx(ctx context.Context, iface hidInterface, d Device, r Reading) Reading {
	verified, ok := identifyAula(ctx, iface)
	if !ok && strings.Contains(strings.ToLower(iface.product), "aula") {
		verified, ok = matchCatalog(iface.product)
	}
	expected, known := matchCatalog(d.Model)
	if !ok || !known || verified.Key != expected.Key || expected.Support != "compx" {
		r.Error = "尚未确认接收器配对型号，请按键唤醒后重新搜索设备"
		return r
	}
	var level, charge byte
	if expected.Key == "f87pro" {
		reply, err := aula.Read(iface.path)
		if err != nil {
			r.Error = err.Error()
			return r
		}
		level, charge = reply.Raw[5], reply.Raw[6]
	} else {
		err := withHID(ctx, iface, true, func(dev *hidDevice) error {
			payload, err := queryCompx(ctx, dev, 0x4A, 2)
			if err != nil {
				return err
			}
			level, charge = payload[0], payload[1]
			if level > 100 || charge != 1 && charge != 0x10 {
				return errors.New("键盘电量或供电状态异常")
			}
			return nil
		})
		if err != nil {
			r.Error = err.Error()
			return r
		}
	}
	r.Source, r.Detail, r.Status, r.Error = "狼蛛 2.4G 电量协议", "键盘上报电量（2.4G）", "放电中", ""
	if charge == 0x10 {
		r.Status = "充电中"
		if expected.Key != "f87pro" || level == 100 {
			if level == 100 {
				r.Extra = "充电时的 100% 可能是固件占位值"
			}
			return r
		}
	}
	r.Level = intPointer(int(level))
	return r
}

type sonixProfile struct {
	command byte
	total   int
}

func sonixChunk(report []byte, command byte, address, size int) []byte {
	if len(report) > 1 && report[0] == 0 {
		report = report[1:]
	}
	if size < 1 || size > 255 || len(report) < 8+size || report[0] != 0x55 || report[1] != command ||
		int(binary.LittleEndian.Uint16(report[3:5])) != address {
		return nil
	}
	return report[8 : 8+size]
}

func querySonix(ctx context.Context, dev *hidDevice, extended bool) ([]byte, error) {
	profiles := []sonixProfile{{0x10, 56}}
	if extended {
		profiles = append(profiles, sonixProfile{0x10, 48}, sonixProfile{0xA0, 64})
	}
	step := min(int(dev.caps.output)-9, int(dev.caps.input)-9, 255)
	if step <= 0 {
		return nil, errors.New("电量接口没有有效的输入/输出报告")
	}
	deadline := time.Now().Add(6 * time.Second)
	for _, profile := range profiles {
		var bytesRead []byte
		for address := 0; address < profile.total && time.Now().Before(deadline); address += step {
			size := min(step, profile.total-address)
			request := make([]byte, dev.caps.output)
			request[1], request[2], request[3] = 0xAA, profile.command, byte(size)
			binary.LittleEndian.PutUint16(request[4:6], uint16(address))
			if profile.command == 0x10 && address+size == profile.total {
				request[7] = 1
			}
			var chunk []byte
			for retry := 0; retry < 2 && chunk == nil && time.Now().Before(deadline); retry++ {
				if err := dev.drain(ctx); err != nil {
					return nil, err
				}
				if err := dev.send(request, false); err != nil {
					return nil, err
				}
				for end := time.Now().Add(500 * time.Millisecond); time.Now().Before(end) && time.Now().Before(deadline); {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					report, err := dev.receive(min(time.Until(end), time.Until(deadline), 150*time.Millisecond))
					if err != nil {
						return nil, err
					}
					chunk = sonixChunk(report, profile.command, address, size)
					if chunk != nil {
						break
					}
				}
			}
			if chunk == nil {
				break
			}
			bytesRead = append(bytesRead, chunk...)
		}
		if len(bytesRead) == profile.total && bytesRead[17] <= 100 && (bytesRead[4] != 0 || bytesRead[5] != 0 || bytesRead[6] != 0 || bytesRead[7] != 0) {
			return bytesRead, nil
		}
	}
	return nil, aula.ErrNoReport
}

func readSonix(ctx context.Context, iface hidInterface, hardware, name string, r Reading) Reading {
	r.Source = "AULA SONiX 设备上报"
	err := withHID(ctx, iface, true, func(dev *hidDevice) error {
		info, err := querySonix(ctx, dev, name == "f87prov2d")
		if err != nil {
			return err
		}
		if hardware == sonixF87SID && !bytes.Equal(info[4:8], []byte{0xA6, 0x38, 8, 0x29}) {
			return errors.New("接收器返回的键盘本体不是已适配的 F87S 8K")
		}
		r.Status, r.Detail = "供电状态未上报", "键盘上报电量 · 充电状态尚未验证"
		if name == "f87prov2d" {
			if info[16] == 0 {
				return errors.New("键盘未处于 2.4G 模式，请切换模式并按键唤醒")
			}
			r.Status, r.Detail = "放电中", "键盘上报电量（2.4G）"
			if info[18] != 0 {
				r.Status = "充电中"
			}
		}
		r.Level, r.Error = intPointer(int(info[17])), ""
		return nil
	})
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

func readRazer(ctx context.Context, iface hidInterface, r Reading) Reading {
	r.Source = "雷蛇电量协议"
	err := withHID(ctx, iface, false, func(dev *hidDevice) error {
		level, err := queryRazer(ctx, dev, 0x80)
		if err != nil {
			return err
		}
		r.Level, r.Status, r.Error = intPointer((int(level)*100+127)/255), "供电状态未上报", ""
		if charging, err := queryRazer(ctx, dev, 0x84); err == nil {
			switch charging {
			case 0:
				r.Status = "放电中"
			case 1:
				r.Status = "充电中"
			}
		}
		r.Detail = fmt.Sprintf("Razer 0x07:0x80 · 原始电量 %d/255", level)
		return nil
	})
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

func queryRazer(ctx context.Context, dev *hidDevice, command byte) (byte, error) {
	packet := make([]byte, 91)
	packet[2] = 0x1F
	packet[6], packet[7], packet[8] = 2, 0x07, command
	var xor byte
	for _, value := range packet[3:89] {
		xor ^= value
	}
	packet[89] = xor
	if err := dev.sendFeature(packet); err != nil {
		return 0, err
	}
	for end := time.Now().Add(600 * time.Millisecond); time.Now().Before(end); {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		time.Sleep(40 * time.Millisecond)
		reply, err := dev.feature(0)
		if err != nil {
			return 0, err
		}
		if len(reply) != 91 || reply[0] != 0 || reply[2] != 0x1F || !bytes.Equal(reply[6:9], packet[6:9]) {
			continue
		}
		xor = 0
		for _, value := range reply[3:89] {
			xor ^= value
		}
		if xor != reply[89] {
			continue
		}
		switch reply[1] {
		case 2:
			return reply[10], nil
		case 4:
			return 0, errors.New("鼠标未连接或正在休眠，请移动鼠标后重试")
		}
	}
	return 0, errors.New("没有收到有效雷蛇电量回复")
}
