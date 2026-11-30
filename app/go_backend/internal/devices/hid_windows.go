package devices

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	digcfPresent    = 0x02
	digcfAllClasses = 0x04
	digcfInterface  = 0x10
	hidSuccess      = 0x00110000
	errNoMoreItems  = syscall.Errno(259)
)

var (
	kernelDLL           = syscall.NewLazyDLL("kernel32.dll")
	getSystemDirectory  = kernelDLL.NewProc("GetSystemDirectoryW")
	hidDLL              = systemDLL("hid.dll")
	setupDLL            = systemDLL("setupapi.dll")
	cfgDLL              = systemDLL("cfgmgr32.dll")
	getHIDGUID          = hidDLL.NewProc("HidD_GetHidGuid")
	getHIDAttributes    = hidDLL.NewProc("HidD_GetAttributes")
	getHIDProduct       = hidDLL.NewProc("HidD_GetProductString")
	getHIDManufacturer  = hidDLL.NewProc("HidD_GetManufacturerString")
	getPreparsed        = hidDLL.NewProc("HidD_GetPreparsedData")
	freePreparsed       = hidDLL.NewProc("HidD_FreePreparsedData")
	getCaps             = hidDLL.NewProc("HidP_GetCaps")
	getValueCaps        = hidDLL.NewProc("HidP_GetValueCaps")
	getUsageValue       = hidDLL.NewProc("HidP_GetUsageValue")
	getFeature          = hidDLL.NewProc("HidD_GetFeature")
	setFeature          = hidDLL.NewProc("HidD_SetFeature")
	setOutput           = hidDLL.NewProc("HidD_SetOutputReport")
	getClassDevs        = setupDLL.NewProc("SetupDiGetClassDevsW")
	enumInterfaces      = setupDLL.NewProc("SetupDiEnumDeviceInterfaces")
	enumDevInfo         = setupDLL.NewProc("SetupDiEnumDeviceInfo")
	getInterfaceDetail  = setupDLL.NewProc("SetupDiGetDeviceInterfaceDetailW")
	destroyDeviceList   = setupDLL.NewProc("SetupDiDestroyDeviceInfoList")
	getDevID            = cfgDLL.NewProc("CM_Get_Device_IDW")
	getParent           = cfgDLL.NewProc("CM_Get_Parent")
	getDevProperty      = cfgDLL.NewProc("CM_Get_DevNode_PropertyW")
	createMutex         = kernelDLL.NewProc("CreateMutexW")
	releaseMutex        = kernelDLL.NewProc("ReleaseMutex")
	createEvent         = kernelDLL.NewProc("CreateEventW")
	resetEvent          = kernelDLL.NewProc("ResetEvent")
	getOverlappedResult = kernelDLL.NewProc("GetOverlappedResult")
	usbRootPattern      = regexp.MustCompile(`(?i)^USB\\VID_([0-9a-f]{4})&PID_([0-9a-f]{4})\\[^\\]+$`)
)

func systemDLL(name string) *syscall.LazyDLL {
	var path [syscall.MAX_PATH]uint16
	length, _, _ := getSystemDirectory.Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	if length > 0 && length < uintptr(len(path)) {
		return syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(path[:length]), name))
	}
	// Win32 returns a valid system directory on supported Windows builds. An
	// absolute fallback avoids a DLL search relative to the working directory.
	return syscall.NewLazyDLL(filepath.Join(`C:\Windows\System32`, name))
}

type guid struct {
	A    uint32
	B, C uint16
	D    [8]byte
}

type devInfo struct {
	size     uint32
	class    guid
	instance uint32
	reserved uintptr
}

type interfaceInfo struct {
	size     uint32
	class    guid
	flags    uint32
	reserved uintptr
}

type propertyKey struct {
	guid guid
	pid  uint32
}

var devicePropertyGUID = guid{0xA45C254E, 0xDF1C, 0x4EFD, [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}}
var busDescriptionKey = propertyKey{guid{0x540B947E, 0x8B40, 0x45BC, [8]byte{0xA8, 0xA2, 0x6A, 0x0B, 0x89, 0x4C, 0xBD, 0xA2}}, 4}

func deviceID(instance uint32) string {
	var value [1024]uint16
	result, _, _ := getDevID.Call(uintptr(instance), uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)), 0)
	if result != 0 {
		return ""
	}
	return syscall.UTF16ToString(value[:])
}

func deviceProperty(instance uint32, key propertyKey, storage []byte) (uint32, uint32) {
	var kind uint32
	size := uint32(len(storage))
	result, _, _ := getDevProperty.Call(uintptr(instance), uintptr(unsafe.Pointer(&key)),
		uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&storage[0])), uintptr(unsafe.Pointer(&size)), 0)
	if result != 0 || size > uint32(len(storage)) {
		return 0, 0
	}
	return kind, size
}

func deviceString(instance uint32, key propertyKey) string {
	var buf [2048]byte
	kind, size := deviceProperty(instance, key, buf[:])
	if kind != 0x12 || size < 2 || size%2 != 0 {
		return ""
	}
	return strings.TrimSpace(decodeWide(buf[:size]))
}

func decodeWide(input []byte) string {
	runes := make([]uint16, len(input)/2)
	for i := range runes {
		runes[i] = binary.LittleEndian.Uint16(input[2*i:])
	}
	return syscall.UTF16ToString(runes)
}

func parentOf(instance uint32) uint32 {
	var parent uint32
	result, _, _ := getParent.Call(uintptr(unsafe.Pointer(&parent)), uintptr(instance), 0)
	if result != 0 {
		return 0
	}
	return parent
}

func usbRoot(instance uint32) (uint32, string, string) {
	for depth := 0; depth < 24 && instance != 0; depth++ {
		id := deviceID(instance)
		if strings.HasPrefix(strings.ToUpper(id), "BTH") {
			break
		}
		if match := usbRootPattern.FindStringSubmatch(id); match != nil {
			return instance, id, strings.ToUpper(match[1] + ":" + match[2])
		}
		instance = parentOf(instance)
	}
	return 0, "", ""
}

type hidCaps struct {
	usage, page, input, output, feature uint16
	reserved                            [17]uint16
	counts                              [10]uint16
}

type hidInterface struct {
	path, product, manufacturer string
	category                    string
	instance, root              uint32
	rootID, hardwareID          string
	vid, pid                    uint16
	caps                        hidCaps
	standard                    bool
}

func listNonHIDPeripherals(ctx context.Context) ([]hidInterface, error) {
	collection, _, err := getClassDevs.Call(0, 0, 0, digcfPresent|digcfAllClasses)
	if collection == uintptr(syscall.InvalidHandle) {
		return nil, err
	}
	defer destroyDeviceList.Call(collection)
	var out []hidInterface
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info := devInfo{size: uint32(unsafe.Sizeof(devInfo{}))}
		ok, _, err := enumDevInfo.Call(collection, uintptr(i), uintptr(unsafe.Pointer(&info)))
		if ok == 0 {
			if errors.Is(err, errNoMoreItems) {
				return out, nil
			}
			return nil, err
		}
		var category string
		class := strings.ToLower(deviceString(info.instance, propertyKey{devicePropertyGUID, 9}))
		switch class {
		case "media", "audioendpoint":
			category = "音频"
		case "xna composite":
			category = "手柄"
		default:
			continue
		}
		root, rootID, hardwareID := usbRoot(info.instance)
		if root == 0 {
			continue
		}
		out = append(out, hidInterface{
			instance: info.instance, root: root, rootID: rootID, hardwareID: hardwareID, category: category,
			product: deviceString(info.instance, propertyKey{devicePropertyGUID, 14}),
		})
	}
}

func listHID(ctx context.Context) ([]hidInterface, error) {
	for _, proc := range []*syscall.LazyProc{getHIDGUID, getClassDevs, enumInterfaces, getInterfaceDetail} {
		if err := proc.Find(); err != nil {
			return nil, err
		}
	}
	var class guid
	getHIDGUID.Call(uintptr(unsafe.Pointer(&class)))
	collection, _, err := getClassDevs.Call(uintptr(unsafe.Pointer(&class)), 0, 0, digcfPresent|digcfInterface)
	if collection == uintptr(syscall.InvalidHandle) {
		return nil, err
	}
	defer destroyDeviceList.Call(collection)
	out := []hidInterface{}
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		iface := interfaceInfo{size: uint32(unsafe.Sizeof(interfaceInfo{}))}
		ok, _, err := enumInterfaces.Call(collection, 0, uintptr(unsafe.Pointer(&class)), uintptr(i), uintptr(unsafe.Pointer(&iface)))
		if ok == 0 {
			if errors.Is(err, errNoMoreItems) {
				break
			}
			return nil, err
		}
		var size uint32
		getInterfaceDetail.Call(collection, uintptr(unsafe.Pointer(&iface)), 0, 0, uintptr(unsafe.Pointer(&size)), 0)
		if size < 8 || size > 8192 {
			continue
		}
		detail := make([]byte, size)
		headerSize := uint32(8)
		if unsafe.Sizeof(uintptr(0)) == 4 {
			headerSize = 6
		}
		binary.LittleEndian.PutUint32(detail, headerSize)
		info := devInfo{size: uint32(unsafe.Sizeof(devInfo{}))}
		ok, _, _ = getInterfaceDetail.Call(collection, uintptr(unsafe.Pointer(&iface)),
			uintptr(unsafe.Pointer(&detail[0])), uintptr(size), 0, uintptr(unsafe.Pointer(&info)))
		if ok == 0 {
			continue
		}
		path := decodeWide(detail[4:])
		root, rootID, hardwareID := usbRoot(info.instance)
		if root == 0 || !strings.HasPrefix(strings.ToLower(path), `\\?\hid#`) {
			continue
		}
		entry, err := probe(path)
		if err != nil {
			continue
		}
		entry.instance, entry.root, entry.rootID, entry.hardwareID = info.instance, root, rootID, hardwareID
		out = append(out, entry)
	}
	return out, nil
}

func probe(path string) (hidInterface, error) {
	dev, err := openHID(path, 0)
	if err != nil {
		return hidInterface{}, err
	}
	defer dev.close()
	attrs := struct {
		Size              uint32
		VID, PID, Version uint16
	}{Size: 12}
	ok, _, err := getHIDAttributes.Call(uintptr(dev.handle), uintptr(unsafe.Pointer(&attrs)))
	if byte(ok) == 0 {
		return hidInterface{}, err
	}
	return hidInterface{
		path: path, product: hidString(dev.handle, getHIDProduct), manufacturer: hidString(dev.handle, getHIDManufacturer),
		vid: attrs.VID, pid: attrs.PID, caps: dev.caps, standard: len(dev.batteryFields()) != 0,
	}, nil
}

func hidString(handle syscall.Handle, proc *syscall.LazyProc) string {
	var value [256]uint16
	ok, _, _ := proc.Call(uintptr(handle), uintptr(unsafe.Pointer(&value[0])), unsafe.Sizeof(value))
	if byte(ok) == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(value[:]))
}

type hidDevice struct {
	path                  *uint16
	handle, reader, event syscall.Handle
	preparsed             uintptr
	caps                  hidCaps
}

func openHID(path string, access uint32) (*hidDevice, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := syscall.CreateFile(name, access, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, err
	}
	d := &hidDevice{path: name, handle: handle}
	ok, _, err := getPreparsed.Call(uintptr(handle), uintptr(unsafe.Pointer(&d.preparsed)))
	if byte(ok) == 0 || d.preparsed == 0 {
		d.close()
		return nil, fmt.Errorf("读取 HID 接口描述失败：%w", err)
	}
	status, _, _ := getCaps.Call(d.preparsed, uintptr(unsafe.Pointer(&d.caps)))
	if uint32(status) != hidSuccess {
		d.close()
		return nil, fmt.Errorf("读取 HID 接口能力失败：0x%08X", uint32(status))
	}
	return d, nil
}

func openQuery(iface hidInterface, write bool) (*hidDevice, error) {
	access := uint32(syscall.GENERIC_READ)
	if write {
		access |= syscall.GENERIC_WRITE
	}
	device, err := openHID(iface.path, access)
	if err != nil && !write {
		return openHID(iface.path, 0)
	}
	return device, err
}

func (d *hidDevice) close() {
	if d.reader != 0 {
		_ = syscall.CloseHandle(d.reader)
	}
	if d.event != 0 {
		_ = syscall.CloseHandle(d.event)
	}
	if d.preparsed != 0 {
		freePreparsed.Call(d.preparsed)
	}
	_ = syscall.CloseHandle(d.handle)
}

func withHID(ctx context.Context, iface hidInterface, write bool, fn func(*hidDevice) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	resource := fmt.Sprintf("hid:%04X:%04X:%s", iface.vid, iface.pid, strings.ToLower(iface.path))
	name, err := syscall.UTF16PtrFromString(fmt.Sprintf(`Local\NexusDeviceQuery_v1_%x`, sha256.Sum256([]byte(resource))))
	if err != nil {
		return err
	}
	raw, _, err := createMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if raw == 0 {
		return err
	}
	mutex := syscall.Handle(raw)
	defer syscall.CloseHandle(mutex)
	deadline := time.Now().Add(30 * time.Second)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := syscall.WaitForSingleObject(mutex, 150)
		if err != nil {
			return err
		}
		if result == syscall.WAIT_OBJECT_0 || result == syscall.WAIT_ABANDONED {
			break
		}
		if result != syscall.WAIT_TIMEOUT || !time.Now().Before(deadline) {
			return errors.New("设备接口正忙，请稍后重试")
		}
	}
	defer releaseMutex.Call(raw)
	d, err := openQuery(iface, write)
	if err != nil {
		return err
	}
	defer d.close()
	return fn(d)
}

func (d *hidDevice) send(report []byte, preferHID bool) error {
	if len(report) == 0 || len(report) != int(d.caps.output) {
		return errors.New("HID 输出报文长度不正确")
	}
	if preferHID {
		result, _, _ := setOutput.Call(uintptr(d.handle), uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
		if byte(result) != 0 {
			return nil
		}
	}
	var count uint32
	if err := syscall.WriteFile(d.handle, report, &count, nil); err != nil {
		return err
	}
	if int(count) != len(report) {
		return errors.New("HID 输出报文写入不完整")
	}
	return nil
}

func (d *hidDevice) feature(id byte) ([]byte, error) {
	if d.caps.feature == 0 || d.caps.feature > 4096 {
		return nil, errors.New("无有效 HID 特征报告长度")
	}
	report := make([]byte, d.caps.feature)
	report[0] = id
	ok, _, err := getFeature.Call(uintptr(d.handle), uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
	if byte(ok) == 0 {
		return nil, err
	}
	return report, nil
}

func (d *hidDevice) sendFeature(report []byte) error {
	if len(report) == 0 || len(report) != int(d.caps.feature) {
		return errors.New("HID 特征报文长度不正确")
	}
	ok, _, err := setFeature.Call(uintptr(d.handle), uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
	if byte(ok) == 0 {
		return err
	}
	return nil
}

func (d *hidDevice) openInput() error {
	if d.reader != 0 {
		return nil
	}
	reader, err := syscall.CreateFile(d.path, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return err
	}
	event, _, err := createEvent.Call(0, 1, 0, 0)
	if event == 0 {
		_ = syscall.CloseHandle(reader)
		return err
	}
	d.reader, d.event = reader, syscall.Handle(event)
	return nil
}

func (d *hidDevice) receive(timeout time.Duration) ([]byte, error) {
	if d.caps.input == 0 || d.caps.input > 4096 {
		return nil, errors.New("无有效 HID 输入报告长度")
	}
	if err := d.openInput(); err != nil {
		return nil, err
	}
	ok, _, err := resetEvent.Call(uintptr(d.event))
	if ok == 0 {
		return nil, err
	}
	buffer := make([]byte, d.caps.input)
	ov := syscall.Overlapped{HEvent: d.event}
	var count uint32
	var pin runtime.Pinner
	pin.Pin(&buffer[0])
	pin.Pin(&ov)
	pin.Pin(&count)
	defer pin.Unpin()
	err = syscall.ReadFile(d.reader, buffer, &count, &ov)
	if errors.Is(err, syscall.ERROR_IO_PENDING) {
		ms := uint32(max(1, (timeout+time.Millisecond-1)/time.Millisecond))
		wait, waitErr := syscall.WaitForSingleObject(d.event, ms)
		if waitErr != nil || wait != syscall.WAIT_OBJECT_0 {
			_ = syscall.CancelIoEx(d.reader, &ov)
			getOverlappedResult.Call(uintptr(d.reader), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&count)), 1)
			return nil, waitErr
		}
		ok, _, err = getOverlappedResult.Call(uintptr(d.reader), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&count)), 0)
		if ok == 0 {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if count > uint32(len(buffer)) {
		return nil, errors.New("HID 报文长度异常")
	}
	return buffer[:count], nil
}

func (d *hidDevice) drain(ctx context.Context) error {
	for range 64 {
		if err := ctx.Err(); err != nil {
			return err
		}
		report, err := d.receive(8 * time.Millisecond)
		if len(report) == 0 || err != nil {
			return err
		}
	}
	return nil
}

type batteryField struct {
	id                byte
	page, usage, link uint16
	minimum, maximum  int32
}

func (d *hidDevice) batteryFields() []batteryField {
	count := d.caps.counts[8]
	if count == 0 || count > 4096 {
		return nil
	}
	descriptors := make([][72]byte, count)
	result, _, _ := getValueCaps.Call(2, uintptr(unsafe.Pointer(&descriptors[0])), uintptr(unsafe.Pointer(&count)), d.preparsed)
	if uint32(result) != hidSuccess || int(count) > len(descriptors) {
		return nil
	}
	var fields []batteryField
	for _, desc := range descriptors[:count] {
		page := binary.LittleEndian.Uint16(desc[:])
		first := binary.LittleEndian.Uint16(desc[56:])
		last := first
		if desc[12] != 0 {
			last = binary.LittleEndian.Uint16(desc[58:])
		}
		for _, usage := range []uint16{0x20, 0x3B, 0x01, 0x66, 0x65} {
			battery := page == 6 && usage == 0x20 || page == 0x0D && usage == 0x3B ||
				page == 0x85 && (usage == 1 || usage == 0x66 || usage == 0x65)
			if battery && usage >= first && usage <= last {
				fields = append(fields, batteryField{desc[2], page, usage, binary.LittleEndian.Uint16(desc[6:]),
					int32(binary.LittleEndian.Uint32(desc[40:])), int32(binary.LittleEndian.Uint32(desc[44:]))})
			}
		}
	}
	return fields
}

func (d *hidDevice) standardLevel() (*int, error) {
	for _, field := range d.batteryFields() {
		if field.maximum <= field.minimum || field.minimum < 0 {
			continue
		}
		report, err := d.feature(field.id)
		if err != nil {
			return nil, err
		}
		var value uint32
		status, _, _ := getUsageValue.Call(2, uintptr(field.page), uintptr(field.link), uintptr(field.usage),
			uintptr(unsafe.Pointer(&value)), d.preparsed, uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
		if uint32(status) != hidSuccess || value < uint32(field.minimum) || value > uint32(field.maximum) {
			continue
		}
		denominator := uint64(field.maximum - field.minimum)
		level := (uint64(value-uint32(field.minimum))*100 + denominator/2) / denominator
		return intPointer(int(level)), nil
	}
	return nil, errors.New("设备未提供有效标准 HID 电量")
}
