//go:build !windows

package activity

import (
	"context"
	"errors"
)

func Run(context.Context, string) error {
	return errors.New("receiver activity requires Windows")
}
