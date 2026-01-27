package tunnel

import (
	"context"
	"net"
	"golang.org/x/crypto/ssh"
)

// ViaSSHDialer implements a custom dialer that routes connections through SSH.
type ViaSSHDialer struct {
	Client *ssh.Client
}

// Dial creates a connection through the SSH tunnel.
func (d *ViaSSHDialer) Dial(ctx context.Context, addr string) (net.Conn, error) {
	return d.Client.Dial("tcp", addr)
}

