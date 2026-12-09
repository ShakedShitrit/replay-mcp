//go:build windows

package bridge

import (
	"context"
	"net"

	"github.com/Microsoft/go-winio"
)

// DialPipe connects to a Windows named pipe.
func DialPipe(ctx context.Context, pipe string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, pipe)
}
