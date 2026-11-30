// Package ghub is an explicit, read-only diagnostic for Logitech G HUB.
package ghub

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"regexp"
	"strings"
	"time"
)

var (
	ErrNoMatchingReceiver = errors.New("G HUB 中没有唯一匹配的 PRO WIRELESS 接收器")
	deviceIDPattern       = regexp.MustCompile(`^dev[A-Za-z0-9_-]+$`)
	batteryPathPattern    = regexp.MustCompile(`^/battery/dev[A-Za-z0-9_-]+/state$`)
	pathSuffix            = regexp.MustCompile(`:\d+$`)
	notAlphaNumeric       = regexp.MustCompile(`[^a-z0-9]`)
)

type Reading struct {
	Level          int      `json:"level"`
	Status         string   `json:"status"`
	RemainingHours *float64 `json:"remaining_hours,omitempty"`
}

type envelope struct {
	Path    string          `json:"path"`
	Payload json.RawMessage `json:"payload"`
	Result  struct {
		Code *string `json:"code"`
	} `json:"result"`
}

type deviceInterface struct {
	Path string `json:"path"`
}

type device struct {
	ID                  string            `json:"id"`
	Type                string            `json:"deviceType"`
	Connected           *bool             `json:"connected"`
	IsConnected         *bool             `json:"isConnected"`
	State               *string           `json:"state"`
	DisplayName         string            `json:"displayName"`
	ExtendedDisplayName string            `json:"extendedDisplayName"`
	Path                string            `json:"path"`
	ActiveInterfaces    []json.RawMessage `json:"activeInterfaces"`
	Capabilities        struct {
		HasBatteryStatus bool `json:"hasBatteryStatus"`
	} `json:"capabilities"`
}

type battery struct {
	DeviceID       string   `json:"deviceId"`
	Percentage     *float64 `json:"percentage"`
	Charging       *bool    `json:"charging"`
	FullyCharged   bool     `json:"fullyCharged"`
	Removed        bool     `json:"isBatteryRemoved"`
	ChargingError  bool     `json:"chargingError"`
	Mileage        *float64 `json:"mileage"`
	MileageSupport string   `json:"batteryMileageSupport"`
}

// Read queries G HUB on 127.0.0.1:9010. usbPaths identifies the selected
// physical receiver. Set uniqueReceiver only when one compatible local receiver
// exists; fallback is allowed only if G HUB has no conflicting path metadata.
func Read(ctx context.Context, usbPaths []string, uniqueReceiver bool) (Reading, error) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	dialer := net.Dialer{Timeout: 800 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp4", loopback)
	if err != nil {
		if ctx.Err() != nil {
			return Reading{}, ctx.Err()
		}
		return Reading{}, errors.New("无法连接本机 G HUB")
	}
	defer conn.Close()
	return read(ctx, conn, usbPaths, uniqueReceiver)
}

func read(ctx context.Context, conn net.Conn, usbPaths []string, uniqueReceiver bool) (Reading, error) {
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return Reading{}, err
		}
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	reading, err := readDevice(conn, usbPaths, uniqueReceiver)
	if ctx.Err() != nil {
		return Reading{}, ctx.Err()
	}
	return reading, err
}

func readDevice(conn net.Conn, usbPaths []string, uniqueReceiver bool) (Reading, error) {
	ws, err := upgrade(conn)
	if err != nil {
		return Reading{}, err
	}
	const devicesPath = "/devices/list"
	data, err := ws.get("nexus-devices", devicesPath)
	if err != nil {
		return Reading{}, err
	}
	var entries struct {
		DeviceInfos []json.RawMessage `json:"deviceInfos"`
	}
	if json.Unmarshal(data, &entries) != nil || entries.DeviceInfos == nil {
		return Reading{}, errors.New("G HUB 设备列表无效")
	}
	devices := candidates(entries.DeviceInfos)
	id := chooseDevice(devices, usbPaths, uniqueReceiver)
	if id == "" {
		return Reading{}, ErrNoMatchingReceiver
	}
	data, err = ws.get("nexus-battery", "/battery/"+id+"/state")
	if err != nil {
		return Reading{}, err
	}
	return decodeReading(data, id)
}

func (ws *socket) get(requestID, path string) (json.RawMessage, error) {
	if path != "/devices/list" && !batteryPathPattern.MatchString(path) {
		return nil, errors.New("G HUB 诊断只能读取设备列表和电量状态")
	}
	request := struct {
		ID   string `json:"msgId"`
		Verb string `json:"verb"`
		Path string `json:"path"`
	}{requestID, "GET", path}
	data, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if err := ws.send(1, data); err != nil {
		return nil, err
	}
	for {
		data, err := ws.receiveText()
		if err != nil {
			return nil, err
		}
		var message envelope
		if json.Unmarshal(data, &message) != nil {
			return nil, errors.New("G HUB 返回了无效消息")
		}
		if message.Path != path {
			continue
		}
		if message.Result.Code != nil && *message.Result.Code != "SUCCESS" {
			return nil, errors.New("G HUB 拒绝读取设备状态")
		}
		return message.Payload, nil
	}
}

func candidates(items []json.RawMessage) []device {
	var selected []device
	for _, item := range items {
		var d device
		if json.Unmarshal(item, &d) == nil && deviceIDPattern.MatchString(d.ID) && proWireless(d) {
			selected = append(selected, d)
		}
	}
	return selected
}

func proWireless(d device) bool {
	if !strings.EqualFold(d.Type, "MOUSE") || (d.Connected != nil && !*d.Connected) ||
		(d.IsConnected != nil && !*d.IsConnected) || !d.Capabilities.HasBatteryStatus {
		return false
	}
	if d.State != nil && *d.State != "ACTIVE" && *d.State != "CONNECTED" {
		return false
	}
	for _, name := range []string{d.DisplayName, d.ExtendedDisplayName} {
		switch notAlphaNumeric.ReplaceAllString(strings.ToLower(name), "") {
		case "prowireless", "prowirelessmouse", "gprowireless", "gprowirelessgamingmouse":
			return true
		}
	}
	return false
}

func chooseDevice(devices []device, usbPaths []string, uniqueReceiver bool) string {
	paths := make(map[string]bool, len(usbPaths))
	for _, path := range usbPaths {
		if path != "" {
			paths[strings.ToUpper(path)] = true
		}
	}
	var exact string
	metadataPresent := false
	seen := make(map[string]bool, len(devices))
	for _, d := range devices {
		if seen[d.ID] {
			return ""
		}
		seen[d.ID] = true
		reported := []string{d.Path}
		for _, raw := range d.ActiveInterfaces {
			var iface deviceInterface
			if json.Unmarshal(raw, &iface) == nil {
				reported = append(reported, iface.Path)
			}
		}
		match := false
		for _, path := range reported {
			if path != "" {
				metadataPresent = true
				match = match || paths[strings.ToUpper(pathSuffix.ReplaceAllString(path, ""))]
			}
		}
		if match {
			if exact != "" {
				return ""
			}
			exact = d.ID
		}
	}
	if exact == "" && uniqueReceiver && len(devices) == 1 && !(len(paths) > 0 && metadataPresent) {
		return devices[0].ID
	}
	return exact
}

func decodeReading(data []byte, id string) (Reading, error) {
	var value battery
	if json.Unmarshal(data, &value) != nil || value.DeviceID != id {
		return Reading{}, errors.New("G HUB 设备标识不匹配")
	}
	if value.Percentage == nil || *value.Percentage < 0 || *value.Percentage > 100 {
		return Reading{}, errors.New("G HUB 电量无效")
	}
	if value.Charging == nil || value.Removed || value.ChargingError {
		return Reading{}, errors.New("G HUB 报告电池状态异常")
	}
	result := Reading{Level: int(math.RoundToEven(*value.Percentage)), Status: "电池供电"}
	if *value.Charging {
		result.Status = "充电中"
	} else if value.FullyCharged {
		result.Status = "已充满"
	}
	if value.MileageSupport == "MILEAGE_SUPPORTED" && value.Mileage != nil &&
		*value.Mileage >= 0 && *value.Mileage <= 10_000 && (*value.Mileage > 0 || *value.Percentage == 0) {
		result.RemainingHours = value.Mileage
	}
	return result, nil
}
