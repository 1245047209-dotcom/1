package tray

import (
	"runtime"
	"strconv"
	"unsafe"
)

const iconSize = 32

var glyphs = map[byte][5]byte{
	'0': {7, 5, 5, 5, 7},
	'1': {2, 6, 2, 2, 7},
	'2': {7, 1, 7, 4, 7},
	'3': {7, 1, 7, 1, 7},
	'4': {5, 5, 7, 1, 1},
	'5': {7, 4, 7, 1, 7},
	'6': {7, 4, 7, 5, 7},
	'7': {7, 1, 2, 2, 2},
	'8': {7, 5, 7, 5, 7},
	'9': {7, 5, 7, 1, 7},
	'+': {0, 2, 7, 2, 0},
	'-': {0, 0, 7, 0, 0},
}

func batteryIcon(instance uintptr, level *int, charging bool) uintptr {
	mask, colors := renderBatteryIcon(level, charging)
	icon, _, _ := createIcon.Call(instance, iconSize, iconSize, 1, 32,
		uintptr(unsafe.Pointer(&mask[0])), uintptr(unsafe.Pointer(&colors[0])))
	runtime.KeepAlive(mask)
	runtime.KeepAlive(colors)
	return icon
}

func renderBatteryIcon(level *int, charging bool) ([]byte, []byte) {
	mask := make([]byte, iconSize*iconSize/8)
	for index := range mask {
		mask[index] = 0xFF
	}
	colors := make([]byte, iconSize*iconSize*4)
	set := func(x, y int, r, g, b byte) {
		y = iconSize - 1 - y
		index := (y*iconSize + x) * 4
		colors[index], colors[index+1], colors[index+2], colors[index+3] = b, g, r, 0xFF
		mask[y*(iconSize/8)+x/8] &^= 1 << (7 - (x % 8))
	}
	for y := 3; y < iconSize-3; y++ {
		for x := 2; x < iconSize-2; x++ {
			switch {
			case x < 5 && y < 6 && x+y < 8,
				x > 26 && y < 6 && x-y > 24,
				x < 5 && y > 25 && y-x > 24,
				x > 26 && y > 25 && x+y > 54:
				continue
			}
			set(x, y, 21, 32, 45)
		}
	}
	label := "--"
	red, green, blue := byte(150), byte(155), byte(160)
	if level != nil && *level >= 0 && *level <= 100 {
		label = strconv.Itoa(*level)
		switch {
		case *level < 30:
			red, green, blue = 255, 107, 107
		case *level < 60:
			red, green, blue = 245, 196, 81
		default:
			red, green, blue = 93, 220, 138
		}
	} else if charging {
		label = "+"
		red, green, blue = 79, 140, 255
	}
	scale := 3
	if len(label) == 3 {
		scale = 2
	}
	width := (4*len(label) - 1) * scale
	yOrigin := (iconSize - 5*scale) / 2
	for index := range label {
		xOrigin := (iconSize-width)/2 + index*4*scale
		for y, row := range glyphs[label[index]] {
			for x := 0; x < 3; x++ {
				if row&(1<<(2-x)) == 0 {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						set(xOrigin+x*scale+sx, yOrigin+y*scale+sy, red, green, blue)
					}
				}
			}
		}
	}
	return mask, colors
}
