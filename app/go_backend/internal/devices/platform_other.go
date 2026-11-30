//go:build !windows

package devices

import (
	"context"
	"errors"
)

var errUnsupported = errors.New("设备查询需要 Windows")

func discoverUSB(context.Context) ([]Device, error)       { return nil, errUnsupported }
func discoverBluetooth(context.Context) ([]Device, error) { return nil, errUnsupported }
func readUSB(_ context.Context, d Device) Reading {
	return Reading{Title: d.Label(), Status: "读取失败", Error: errUnsupported.Error()}
}
func readBluetooth(ctx context.Context, d Device) Reading { return readUSB(ctx, d) }
