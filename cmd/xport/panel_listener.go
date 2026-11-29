package main

import (
	"context"
	"net"
)

// panelListenConfig opts out of Go's default MPTCP listener behavior.
// This is an attack-surface reduction, not a substitute for kernel updates.
func panelListenConfig() net.ListenConfig {
	var lc net.ListenConfig
	lc.SetMultipathTCP(false)
	return lc
}

func panelListener(address string) (net.Listener, error) {
	return panelListenerWithContext(context.Background(), address)
}

func panelListenerWithContext(ctx context.Context, address string) (net.Listener, error) {
	config := panelListenConfig()
	return config.Listen(ctx, "tcp", address)
}
