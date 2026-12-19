//go:build linux

package manage

import (
	"bytes"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Exercise the actual Add form -> Setup link -> both TOMLs, not just
// hand-built engine options. specFromNew can tune the host and create TLS
// files, so only run inside a disposable Linux VM.
func TestPanelReverseUploadAndReply(t *testing.T) {
	bin := os.Getenv("BACKPACK_CURRENT_BINARY")
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" || bin == "" {
		t.Skip("requires disposable VM and prebuilt binary")
	}
	for _, tr := range []string{"tcp", "tcpmux", "ws", "wss", "wsmux", "wssmux"} {
		t.Run(tr, func(t *testing.T) {
			listen := func() net.Listener {
				l, err := net.Listen("tcp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { l.Close() })
				return l
			}
			port := func(l net.Listener) string { return strconv.Itoa(l.Addr().(*net.TCPAddr).Port) }
			backend, entry, control := listen(), listen(), listen()
			dst := entry.Addr().String()
			form := NewTunnel{Role: "server", Name: "form-" + tr, Transport: tr, TunnelPort: port(control), Ports: port(entry) + "=" + port(backend), Token: NewToken(), Preset: PresetTurbo}
			entry.Close()
			control.Close()
			s, err := specFromNew(form)
			if err != nil {
				t.Fatal(err)
			}
			link, err := DecodeShareLink(pendingReverseLink(s, "127.0.0.1", linkExtras{}))
			if err != nil {
				t.Fatal(err)
			}
			k := reverseClientFromLink(link, link.Host)
			if k.Token != s.Token || k.Transport != s.Transport || k.Preset != s.Preset {
				t.Fatal("mismatched setup link")
			}
			up := bytes.Repeat([]byte("upload"), 50001)
			down := bytes.Repeat([]byte("reply"), 20003)
			go func() {
				c, err := backend.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(12 * time.Second))
				b, err := io.ReadAll(io.LimitReader(c, int64(len(up)+1)))
				if err == nil && bytes.Equal(b, up) {
					c.Write(down)
				}
			}()
			dir := t.TempDir()
			for _, side := range []TunnelSpec{s, k} {
				path := filepath.Join(dir, side.Name+".toml")
				if err := os.WriteFile(path, []byte(side.Render()), 0600); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(bin, "-c", path)
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
			}
			var c net.Conn
			for until := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
				c, err = net.DialTimeout("tcp", dst, time.Second)
				if err == nil {
					break
				}
				if time.Now().After(until) {
					t.Fatal(err)
				}
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(15 * time.Second))
			if _, err := c.Write(up); err != nil {
				t.Fatal(err)
			}
			if err := c.(*net.TCPConn).CloseWrite(); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, len(down))
			if n, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, down) {
				t.Fatalf("received %d of %d bytes after upload: %v", n, len(down), err)
			}
		})
	}
}
