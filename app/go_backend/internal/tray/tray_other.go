//go:build !windows

package tray

import (
	"context"
	"errors"
)

var errUnavailable = errors.New("Nexus tray requires Windows")

func Run(context.Context, Options) error         { return errUnavailable }
func Running(string) bool                        { return false }
func Reload(string) bool                         { return false }
func RequestQuit(string) bool                    { return false }
func NotifyLowBattery(string, int, bool) bool    { return false }
func AutostartEnabled() (bool, error)            { return false, errUnavailable }
func SetAutostart(string, bool) error            { return errUnavailable }
func RebuildDesktopLinks(string, string) error   { return errUnavailable }
func RebuildStartMenuLinks(string, string) error { return errUnavailable }
