package e2e

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

// This backend does not echo as it reads. It checks the entire upload first,
// then returns a different payload. Some protocols delimit the body with FIN.
func uploadPair(t *testing.T, transport string, eof bool, id byte) func() error {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	up := bytes.Repeat([]byte{id, 0x93, 0x12, 0x65}, 256*1024+1)
	down := bytes.Repeat([]byte{0x41, id}, 160*1024+1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(15 * time.Second))
				b := make([]byte, len(up))
				if _, err := io.ReadFull(c, b); err != nil || !bytes.Equal(b, up) {
					return
				}
				if eof {
					if n, err := c.Read(b[:1]); n != 0 || err != io.EOF {
						return
					}
				}
				c.Write(down)
			}()
		}
	}()
	tunnelPort, entry := freePort(t), freePort(t)
	token := fmt.Sprintf("upload-test-token-1234567890123456-%d", id)
	srv := baseServerConfig(transport, tunnelPort, entry, l.Addr().String(), token)
	cli := baseClientConfig(transport, fmt.Sprintf("127.0.0.1:%d", tunnelPort), token, nil)
	tn := runPair(t, srv, cli, entry, tunnelPort)
	return func() error {
		deadline := time.Now().Add(tunnelReadyTimeout)
		var c net.Conn
		var err error
		for {
			c, err = net.DialTimeout("tcp", tn.Entry, time.Second)
			if err == nil {
				break
			}
			if time.Now().After(deadline) {
				return err
			}
			time.Sleep(50 * time.Millisecond)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(15 * time.Second))
		if n, err := c.Write(up); err != nil || n != len(up) {
			return fmt.Errorf("upload %d/%d: %v", n, len(up), err)
		}
		if eof {
			if err := c.(*net.TCPConn).CloseWrite(); err != nil {
				return err
			}
		}
		reply := make([]byte, len(down))
		if n, err := io.ReadFull(c, reply); err != nil || !bytes.Equal(reply, down) {
			return fmt.Errorf("response after upload %d/%d: %v", n, len(down), err)
		}
		return nil
	}
}

func TestUploadAndIndependentReply(t *testing.T) {
	for _, tr := range plainTransports {
		for _, eof := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fin=%t", tr, eof), func(t *testing.T) {
				if err := uploadPair(t, tr, eof, 1)(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestIndependentSimultaneousUploads(t *testing.T) {
	a := uploadPair(t, "tcp", false, 1)
	b := uploadPair(t, "ws", false, 2)
	result := make(chan error, 2)
	for _, run := range []func() error{a, b} {
		go func() { result <- run() }()
	}
	for range 2 {
		if err := <-result; err != nil {
			t.Error(err)
		}
	}
}
