package database

import (
	"context"
	"net"
	"testing"
)

func TestDialIPv4UsesIPv4(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	conn, err := dialIPv4(context.Background(), "tcp6", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial IPv4 listener: %v", err)
	}
	defer conn.Close()

	remote, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok || remote.IP.To4() == nil {
		t.Fatalf("remote address = %v, want IPv4", conn.RemoteAddr())
	}
}
