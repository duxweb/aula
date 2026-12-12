package plugin

import (
	"os"
	"runtime"
	"time"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
)

// Serve runs a process plugin for the lifetime of its launching host.
func Serve(newService func(*goplugin.GRPCBroker) Service) {
	// A crashed host cannot send the shutdown RPC. On Unix the OS reparents
	// its children, even while a plugin is blocked in initialization.
	if runtime.GOOS != "windows" && os.Getenv(Handshake.MagicCookieKey) == Handshake.MagicCookieValue {
		parent := os.Getppid()
		done := make(chan struct{})
		defer close(done)
		go func() {
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				select {
				case <-done:
					return
				case <-tick.C:
					if os.Getppid() != parent {
						os.Exit(0)
					}
				}
			}
		}()
	}
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: Handshake,
		Plugins:         map[string]goplugin.Plugin{"module": &RPCPlugin{NewService: newService}},
		GRPCServer: func(options []grpc.ServerOption) *grpc.Server {
			return grpc.NewServer(append(options, grpc.MaxRecvMsgSize(32<<20), grpc.MaxSendMsgSize(32<<20))...)
		},
	})
}
