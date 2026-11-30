package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nexus.local/backend/internal/devices"
)

type message map[string]any

type observation struct {
	reading devices.Reading
	at      time.Time
	trend   []int
}

func charging(reading devices.Reading) bool {
	return reading.Status == "charging" || reading.Status == "充电中"
}

func power(reading devices.Reading) string {
	switch reading.Status {
	case "charging", "充电中":
		return "充电中"
	case "discharging", "放电中", "电池供电":
		return "电池供电"
	case "full", "已充满":
		return "已充满"
	case "", "unknown", "未知":
		return "—"
	default:
		return reading.Status
	}
}

func levelText(level *int) string {
	if level == nil {
		return "—"
	}
	return fmt.Sprintf("%d%%", *level)
}

func title(d devices.Device) string {
	if d.ID == defaultID {
		return "狼蛛 F87 Pro"
	}
	if d.Manufacturer != "" && d.Manufacturer != "未提供" && !strings.Contains(strings.ToLower(d.Model), strings.ToLower(d.Manufacturer)) {
		return d.Manufacturer + " " + d.Model
	}
	return d.Model
}

func kind(d devices.Device) string {
	category, model := strings.ToLower(d.Category), strings.ToLower(d.Model)
	switch {
	case d.ID == defaultID, strings.Contains(category, "键盘"), category == "keyboard":
		return "keyboard"
	case strings.Contains(category, "鼠标"), category == "mouse":
		return "mouse"
	case strings.Contains(category, "耳机"), category == "audio", strings.Contains(model, "buds"):
		return "audio"
	case d.Transport == "bluetooth":
		return "bluetooth"
	default:
		return "usb"
	}
}

func connection(d devices.Device) string {
	if d.Transport == "bluetooth" {
		return "蓝牙"
	}
	if d.Wireless {
		return "2.4G 无线"
	}
	return "USB"
}

func artwork(base string, d devices.Device) string {
	candidates := []string{d.ProductImage}
	switch {
	case d.ID == defaultID:
		candidates = append(candidates, "assets/optimized/keyboard-small.png", "assets/aula-f87-pro-product.png")
	case strings.Contains(strings.ToLower(d.Model), "v2d"):
		candidates = append(candidates, "assets/aula-f87-pro-v2d-product.png")
	case strings.EqualFold(d.HardwareID, "046D:C539"):
		candidates = append(candidates, "assets/optimized/mouse-crop.png", "assets/logitech-pro-wireless.png")
	case strings.EqualFold(d.HardwareID, "046D:C53F"):
		candidates = append(candidates, "assets/logitech-g304-black.png")
	case strings.Contains(strings.ToLower(d.Model), "beats studio buds"):
		candidates = append(candidates, "assets/optimized/beats-crop.png", "assets/beats-studio-buds-red.png")
	}
	for _, path := range candidates {
		path = filepath.ToSlash(filepath.Clean(path))
		if strings.HasPrefix(path, "assets/") {
			if info, err := os.Stat(filepath.Join(base, filepath.FromSlash(path))); err == nil && info.Mode().IsRegular() {
				return path
			}
		}
	}
	return ""
}

func remaining(hours *float64) string {
	if hours == nil {
		return "正在估算…"
	}
	if *hours <= 0 {
		return "电量即将耗尽"
	}
	minutes := math.Max(5, math.Round(*hours*12)*5)
	if minutes < 60 {
		return fmt.Sprintf("约 %.0f 分钟", minutes)
	}
	if *hours < 48 {
		return fmt.Sprintf("约 %.1f 小时", minutes/60)
	}
	return fmt.Sprintf("约 %.1f 天", *hours/24)
}

func (p *panel) snapshot() message {
	rows, rings := []message{}, []message{}
	connected, lowCount := 0, 0
	earbuds := false
	for _, device := range p.members.entries() {
		obs, observed := p.readings[device.ID]
		read := obs.reading
		label, category, link := title(device), kind(device), connection(device)
		if read.ReportedModel != "" && device.ID != defaultID {
			label = read.ReportedModel
		}
		status, source, timestamp := power(read), read.Source, "—"
		if !observed {
			status = "正在读取…"
		}
		if read.Error != "" {
			status = read.Error
		}
		if !obs.at.IsZero() {
			timestamp = obs.at.Format("15:04:05")
		}
		isConnected := read.Connected == nil || *read.Connected
		if isConnected && observed {
			connected++
		}
		low := read.Level != nil && *read.Level < 10 && !charging(read) && read.Error == ""
		if low {
			lowCount++
		}
		components := []message{}
		for _, part := range []struct{ key, label string }{{"left", "左耳"}, {"right", "右耳"}, {"case", "充电仓"}} {
			if sample, ok := read.Components[part.key]; ok {
				components = append(components, message{"label": part.label, "level": levelText(sample.Level), "time": timestamp, "charging": sample.Charging})
				if part.key == "case" {
					rings = append(rings, message{"id": device.ID, "kind": "case", "label": part.label, "level": sample.Level, "charging": sample.Charging})
				}
				earbuds = true
			}
		}
		details := []message{{"label": "连接方式", "value": link}, {"label": "供电状态", "value": power(read)},
			{"label": "读数来源", "value": source}, {"label": "读取时间", "value": timestamp}, {"label": "硬件 ID", "value": device.HardwareID}}
		if device.ID == defaultID {
			hint := remaining(p.runtimeHours)
			if charging(read) {
				hint = "充电中"
			}
			if read.Error != "" {
				hint = "—"
			}
			details = append(details, message{"label": "续航", "value": hint})
		}
		rows = append(rows, message{
			"id": device.ID, "name": label, "kind": category, "status": status, "connection": link, "power": power(read),
			"low": low, "connected": isConnected, "asset": artwork(p.base, device),
			"details": message{"level": levelText(read.Level), "caption": source, "timestamp": timestamp, "detail": read.Detail,
				"source": source, "status": status, "low": low, "history": obs.trend, "historySpan": "本次运行记录", "components": components, "rows": details},
		})
		rings = append(rings, message{"id": device.ID, "kind": category, "label": label, "level": read.Level, "charging": charging(read)})
	}
	theme := p.cfg.Theme
	if theme == "system" {
		theme = "light"
		if windowsDark() {
			theme = "dark"
		}
	}
	summary := fmt.Sprintf("%d 台设备 · %d 台已连接", len(rows), connected)
	if len(rows) == 0 {
		summary = "暂无设备"
	}
	updated, note := "", ""
	if !p.lastRefresh.IsZero() {
		updated = "更新于 " + p.lastRefresh.Format("15:04:05")
	}
	if earbuds {
		note = "耳机显示左右耳中较低的一侧。"
	}
	return message{"type": "snapshot", "theme": theme, "font": p.cfg.Font, "glass": p.cfg.Glass, "glassLevel": p.cfg.GlassLevel,
		"gpu": p.cfg.GPU, "summary": summary, "summaryLow": lowCount > 0, "updated": updated, "refreshing": p.refreshing,
		"rings": rings, "devices": rows, "earbudNote": note}
}
