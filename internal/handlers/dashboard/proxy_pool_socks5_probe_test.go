package dashboard

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

// startMockSocks5 starts a minimal RFC 1928 SOCKS5 server supporting optional
// username/password authentication and accepting CONNECT to any host.
func startMockSocks5(t *testing.T, wantUser, wantPass string) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleMockSocks5Conn(c, wantUser, wantPass)
		}
	}()
	return ln.Addr().String(), func() {
		_ = ln.Close()
		<-done
	}
}

func handleMockSocks5Conn(c net.Conn, wantUser, wantPass string) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))

	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil || hdr[0] != 0x05 {
		return // Non-SOCKS5 (e.g. HTTP CONNECT) gets immediate EOF
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}

	if wantUser != "" {
		// Require RFC 1929 username/password auth (method 0x02).
		_, _ = c.Write([]byte{0x05, 0x02})
		authHdr := make([]byte, 2)
		if _, err := io.ReadFull(c, authHdr); err != nil || authHdr[0] != 0x01 {
			return
		}
		uBuf := make([]byte, authHdr[1])
		if _, err := io.ReadFull(c, uBuf); err != nil {
			return
		}
		pLen := make([]byte, 1)
		if _, err := io.ReadFull(c, pLen); err != nil {
			return
		}
		pBuf := make([]byte, pLen[0])
		if _, err := io.ReadFull(c, pBuf); err != nil {
			return
		}
		if string(uBuf) != wantUser || string(pBuf) != wantPass {
			_, _ = c.Write([]byte{0x01, 0x01})
			return
		}
		_, _ = c.Write([]byte{0x01, 0x00})
	} else {
		_, _ = c.Write([]byte{0x05, 0x00})
	}

	// Read CONNECT request: VER CMD RSV ATYP ...
	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil || req[0] != 0x05 || req[1] != 0x01 {
		return
	}
	switch req[3] {
	case 0x01: // IPv4 + port
		_, _ = io.ReadFull(c, make([]byte, 6))
	case 0x03: // domain + port
		dl := make([]byte, 1)
		if _, err := io.ReadFull(c, dl); err != nil {
			return
		}
		_, _ = io.ReadFull(c, make([]byte, int(dl[0])+2))
	case 0x04: // IPv6 + port
		_, _ = io.ReadFull(c, make([]byte, 18))
	default:
		return
	}
	// Reply success (0x00), bound 0.0.0.0:0.
	_, _ = c.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
}

func TestProbeProxyAddress_Socks5Handshake(t *testing.T) {
	addr, stop := startMockSocks5(t, "alice", "secret")
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := probeProxyTyped(ctx, "socks5://alice:secret@"+addr, "socks5"); err != nil {
		t.Fatalf("valid socks5 probe failed: %v", err)
	}
	if err := probeProxyTyped(ctx, "socks5h://alice:secret@"+addr, "socks5"); err != nil {
		t.Fatalf("valid socks5h probe failed: %v", err)
	}
	if err := probeProxyTyped(ctx, "socks5://alice:wrong@"+addr, "socks5"); err == nil {
		t.Fatal("expected bad password to fail socks5 probe")
	}
}
