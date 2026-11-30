//go:build !windows

package beats

import (
	"context"
	"errors"
)

var unsupported = errors.New("Beats RFCOMM 需要 Windows")

func ensurePaired(context.Context, uint64) error                    { return unsupported }
func dialRFCOMM(context.Context, uint64, [16]byte) (channel, error) { return nil, unsupported }
