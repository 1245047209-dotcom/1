package devices

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

var logitechTransactions atomic.Uint32
var g304Model = regexp.MustCompile(`^(?:logitech )?(g304|g305)(?: lightspeed)?(?: wireless)?(?: gaming)?(?: mouse)?$`)

// LiPo calibration for Logitech PRO WIRELESS, from the existing HID++ adapter.
var voltageThresholds = [...]int{
	4186, 4156, 4143, 4133, 4122, 4113, 4103, 4094, 4086, 4075,
	4067, 4059, 4051, 4043, 4035, 4027, 4019, 4011, 4003, 3997,
	3989, 3983, 3976, 3969, 3961, 3955, 3949, 3942, 3935, 3929,
	3922, 3916, 3909, 3902, 3896, 3890, 3883, 3877, 3870, 3865,
	3859, 3853, 3848, 3842, 3837, 3833, 3828, 3824, 3819, 3815,
	3811, 3808, 3804, 3800, 3797, 3793, 3790, 3787, 3784, 3781,
	3778, 3775, 3772, 3770, 3767, 3764, 3762, 3759, 3757, 3754,
	3751, 3748, 3744, 3741, 3737, 3734, 3730, 3726, 3724, 3720,
	3717, 3714, 3710, 3706, 3702, 3697, 3693, 3688, 3683, 3677,
	3671, 3666, 3662, 3658, 3654, 3646, 3633, 3612, 3579, 3537,
}

func estimateProVoltage(millivolts int) int {
	for i, threshold := range voltageThresholds {
		if millivolts >= threshold {
			return 100 - i
		}
	}
	return 0
}

func hidppReply(reply []byte, feature, transaction byte) ([]byte, error) {
	if len(reply) < 4 || reply[1] != 1 {
		return nil, nil
	}
	if (reply[0] == 0x10 || reply[0] == 0x11) && (reply[2] == 0xFF || reply[2] == 0x8F) &&
		len(reply) >= 6 && reply[3] == feature && reply[4] == transaction {
		return nil, fmt.Errorf("鼠标返回协议错误 0x%02X", reply[5])
	}
	if reply[0] != 0x11 || reply[2] != feature || reply[3] != transaction {
		return nil, nil
	}
	if len(reply) != 20 {
		return nil, errors.New("鼠标响应的数据长度异常")
	}
	return reply[4:], nil
}

func hidppQuery(ctx context.Context, dev *hidDevice, feature, function byte, params []byte) ([]byte, error) {
	if len(params) > 16 {
		return nil, errors.New("HID++ 查询参数过长")
	}
	for range 2 {
		transaction := function<<4 | byte(8+(logitechTransactions.Add(1)-1)%8)
		packet := make([]byte, 20)
		packet[0], packet[1], packet[2], packet[3] = 0x11, 1, feature, transaction
		copy(packet[4:], params)
		if err := dev.drain(ctx); err != nil {
			return nil, err
		}
		if err := dev.send(packet, true); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(500 * time.Millisecond)
		for left := time.Until(deadline); left > 0; left = time.Until(deadline) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			reply, err := dev.receive(min(left, 100*time.Millisecond))
			if err != nil {
				return nil, err
			}
			payload, err := hidppReply(reply, feature, transaction)
			if err != nil || payload != nil {
				return payload, err
			}
		}
	}
	return nil, errors.New("鼠标未响应，请移动鼠标或按键唤醒后重试")
}

func logitechFeature(ctx context.Context, dev *hidDevice, id uint16) (byte, error) {
	payload, err := hidppQuery(ctx, dev, 0, 0, []byte{byte(id >> 8), byte(id)})
	if err != nil {
		return 0, err
	}
	if payload[0] == 0 {
		return 0, fmt.Errorf("鼠标不支持 HID++ 功能 0x%04X", id)
	}
	return payload[0], nil
}

func logitechName(ctx context.Context, dev *hidDevice) (string, error) {
	index, err := logitechFeature(ctx, dev, 0x0005)
	if err != nil {
		return "", err
	}
	info, err := hidppQuery(ctx, dev, index, 0, nil)
	if err != nil {
		return "", err
	}
	n := int(info[0])
	if n < 1 || n > 128 {
		return "", errors.New("鼠标报告的型号名称长度异常")
	}
	name := make([]byte, 0, n)
	for len(name) < n {
		part, err := hidppQuery(ctx, dev, index, 1, []byte{byte(len(name))})
		if err != nil {
			return "", err
		}
		name = append(name, part[:min(len(part), n-len(name))]...)
	}
	return strings.Join(strings.Fields(strings.ToLower(string(name))), " "), nil
}

func readLogitech(ctx context.Context, iface hidInterface, id string, r Reading) Reading {
	r.Source = "HID++ 2.0"
	err := withHID(ctx, iface, true, func(dev *hidDevice) error {
		name, err := logitechName(ctx, dev)
		if err != nil {
			return err
		}
		if id == g304ID {
			model := g304Model.FindStringSubmatch(name)
			if model == nil {
				return errors.New("配对鼠标尚未确认为 G304 / G305，请移动鼠标唤醒后重试")
			}
			r.ReportedModel = strings.ToUpper(model[1])
			r.Title = "Logitech " + r.ReportedModel
			index, err := logitechFeature(ctx, dev, 0x1000)
			if err != nil {
				return err
			}
			payload, err := hidppQuery(ctx, dev, index, 0, nil)
			if err != nil {
				return err
			}
			if payload[0] > 100 || payload[1] > 100 || payload[2] != 0 {
				return errors.New("鼠标报告异常电池状态或百分比，请检查 AA 电池")
			}
			r.Source, r.Detail, r.Status, r.Coarse, r.Error =
				"HID++ 分档电量", "设备分档电量 · AA 电池", "未上报电量", true, ""
			if payload[0] != 0 {
				r.Level, r.Status = intPointer(int(payload[0])), "电池供电"
				if payload[1] != 0 {
					r.Detail += fmt.Sprintf(" · 下一档 %d%%", payload[1])
				}
			}
			return nil
		}
		if name != "pro wireless" && name != "g pro wireless" && name != "g pro wireless gaming mouse" {
			return errors.New("当前型号未校准，暂不换算百分比")
		}
		index, err := logitechFeature(ctx, dev, 0x1001)
		if err != nil {
			return err
		}
		payload, err := hidppQuery(ctx, dev, index, 0, nil)
		if err != nil {
			return err
		}
		mv := int(binary.BigEndian.Uint16(payload[:2]))
		if mv < 2500 || mv > 4500 {
			return errors.New("电池电压超出有效范围，已忽略异常数据")
		}
		status := "电池供电"
		if payload[2]&0x80 != 0 {
			switch payload[2] & 7 {
			case 0:
				status = "充电中"
			case 1:
				status = "已充满"
			case 2:
				status = "已接电，未充电"
			default:
				return errors.New("鼠标报告充电异常或未知供电状态")
			}
		}
		r.Level, r.VoltageMV, r.Estimated, r.Status, r.Error = intPointer(estimateProVoltage(mv)), intPointer(mv), true, status, ""
		r.Detail = fmt.Sprintf("HID++ 直读 · %.3f V · 电量按电压估算", float64(mv)/1000)
		return nil
	})
	if err != nil {
		r.Error = err.Error()
	}
	return r
}
