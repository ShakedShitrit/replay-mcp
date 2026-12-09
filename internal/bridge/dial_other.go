//go:build !windows

package bridge

import (
	"context"
	"errors"
	"net"
)

// DialPipe is unavailable off Windows: Rocket League + BakkesMod run on Windows only.
func DialPipe(ctx context.Context, pipe string) (net.Conn, error) {
	return nil, errors.New("named pipes require Windows")
}
