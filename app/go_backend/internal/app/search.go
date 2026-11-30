package app

import (
	"context"
	"fmt"
	"strings"

	"nexus.local/backend/internal/devices"
)

const automaticModel = "自动识别"

type searchSession struct {
	mode            string
	showOther, busy bool
	generation      int
	cancel          context.CancelFunc
	err             error
	items           []devices.Device
	edited          map[string]bool
}

func (p *panel) scan(mode string, showOther bool) {
	if mode != "bluetooth" {
		mode = "usb"
	}
	if p.search.cancel != nil {
		p.search.cancel()
	}
	ctx, cancel := context.WithCancel(p.ctx)
	p.search = searchSession{mode: mode, showOther: showOther, busy: true, cancel: cancel,
		generation: p.search.generation + 1, edited: map[string]bool{}}
	generation := p.search.generation
	p.send(p.searchFields("", false))
	go func() {
		items, err := devices.Discovery(ctx, mode)
		p.finish(func() {
			if generation != p.search.generation {
				return
			}
			p.search.items, p.search.err, p.search.busy = items, err, false
			p.send(p.searchFields("", false))
		})
	}()
}

func (p *panel) handleSearch(event action) {
	if event.Name == "searchScan" {
		p.scan(event.SearchMode, event.ShowOther)
		return
	}
	if event.Name == "searchShowOther" {
		p.search.showOther = event.Enabled
		p.send(p.searchFields("", false))
		return
	}
	for i, device := range p.search.items {
		if !strings.EqualFold(device.InstanceID, event.InstanceID) {
			continue
		}
		switch event.Name {
		case "searchSetModel", "searchSetVariant":
			model, variant := event.Model, 0
			if event.Name == "searchSetVariant" {
				model, variant = device.Model, event.Variant
			}
			if model == automaticModel {
				p.scan(p.search.mode, p.search.showOther)
				return
			}
			selection, err := devices.SetModel(device, model, variant)
			if err != nil {
				p.send(p.searchFields(err.Error(), true))
				return
			}
			p.search.items[i], p.search.edited[device.InstanceID] = selection, true
			p.send(p.searchFields("已选择 "+selection.Model+"。", false))
		case "searchAdd":
			err := p.updateMembers(func(m *membership) { m.add(device) })
			if err != nil {
				p.send(p.searchFields("添加失败："+err.Error(), true))
				return
			}
			delete(p.search.edited, device.InstanceID)
			p.send(p.searchFields("已保存 "+device.Model+"。", false))
			p.refresh()
		}
		return
	}
}

func (p *panel) searchFields(feedback string, failed bool) message {
	items := []message{}
	status, empty, details := "", "", ""
	switch {
	case p.search.busy:
		status, empty = "正在查找设备…", "正在查找设备…"
	case p.search.err != nil:
		status, empty, details = "搜索失败", "搜索失败，请点「重新搜索」", p.search.err.Error()
	default:
		for _, d := range p.search.items {
			if p.search.mode != "bluetooth" && !d.Wireless && !d.BatterySupported && !p.search.showOther {
				continue
			}
			button := "添加"
			added := p.members.idFor(d) != ""
			if added {
				button = "已添加"
				if p.search.edited[d.InstanceID] {
					button = "更新"
				}
			} else if !d.Wireless && d.Transport == "usb" && !d.BatterySupported {
				button = "仍然添加"
			}
			eligible := d.Transport == "usb" && (strings.EqualFold(d.Manufacturer, "AULA") || strings.EqualFold(d.HardwareID, "3554:FA09") || strings.HasPrefix(strings.ToUpper(d.HardwareID), "0C45:FEF"))
			selected := automaticModel
			variants := []devices.Variant{}
			if eligible {
				for _, model := range devices.CatalogModels() {
					if !strings.EqualFold(model, d.Model) {
						continue
					}
					selected = d.Model
					if !isDefault(d) {
						variants = devices.CatalogVariants(d)
					}
					break
				}
			}
			full := strings.TrimSpace(connection(d) + " · " + d.HardwareID + "\n" + d.Description + "\n" + d.InstanceID)
			items = append(items, message{"instanceId": d.InstanceID, "model": d.Model, "subtitle": connection(d) + " · " + d.HardwareID,
				"action": button, "transport": d.Transport, "asset": artwork(p.base, d), "aulaEligible": eligible, "selectedModel": selected,
				"selectedVariant": d.ProductVariant, "variants": variants, "details": d.Description, "fullDetails": full})
		}
		status = fmt.Sprintf("找到 %d 台设备", len(items))
		if len(items) == 0 {
			empty, details = "未找到可显示的 USB 设备", "插入接收器后重新搜索，或打开「显示待确认的 USB 设备」。"
			if p.search.mode == "bluetooth" {
				empty, details = "未找到已配对的蓝牙设备", "请先在 Windows 蓝牙设置中完成配对。"
			}
		}
	}
	hint := "打开下方选项可查看电量支持待确认的 USB 设备。"
	if p.search.mode == "bluetooth" {
		hint = "列表来自 Windows 已配对的蓝牙设备。"
	}
	models := append([]string{automaticModel}, devices.CatalogModels()...)
	return message{"type": "searchState", "searchMode": p.search.mode, "searchBusy": p.search.busy, "showOther": p.search.showOther,
		"status": status, "placeholderTitle": empty, "placeholderDetail": details, "hint": hint,
		"aulaModels": models, "searchItems": items, "feedback": feedback, "feedbackError": failed}
}
