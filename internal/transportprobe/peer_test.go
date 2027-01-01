package transportprobe

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPeerCheckGuards(t *testing.T) {
	var p PeerCheck
	for _, ip := range []string{"0.0.0.0", "127.0.0.1", "::1", "10.0.0.1", "169.254.169.254", "example.com"} {
		if _, err := p.Receive(context.Background(), "udp", ip, 0, 30, 10, 20); err == nil {
			t.Error("accepted", ip)
		}
	}
	for _, code := range []string{"", "bp-peer.", "bp-peer.X", "bp-peer." + strings.Repeat("a", 513)} {
		if p.Send(context.Background(), code) == nil {
			t.Error("accepted invalid invitation")
		}
	}
}
func TestPeerCheckTransfer(t *testing.T) {
	if os.Getenv("BP_ISOLATED_PEER_QA") != "1" {
		t.Skip("requires isolated test network with 192.0.2.9 assigned")
	}
	for _, proto := range []string{"tcp", "udp"} {
		t.Run(proto, func(t *testing.T) {
			var rx, tx PeerCheck
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			code, err := rx.Receive(ctx, proto, "192.0.2.9", 0, 15, 5, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = rx.Receive(ctx, proto, "192.0.2.9", 0, 15, 5, 0); err == nil {
				t.Fatal("allowed concurrent check")
			}
			data, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(code, "bp-peer."))
			var offer PeerOffer
			if json.Unmarshal(data, &offer) != nil {
				t.Fatal("invalid offer")
			}
			offer.Key[0] ^= 1
			if offer.echo(ctx, 0) || rx.State().Received != 0 {
				t.Fatal("accepted wrong key")
			}
			if err := tx.Send(ctx, code); err != nil {
				t.Fatal(err)
			}
			for (rx.State().Status != "passed" || tx.State().Status != "passed") && ctx.Err() == nil {
				time.Sleep(10 * time.Millisecond)
			}
			if ctx.Err() != nil || rx.State().Received != 5 || tx.State().Received != 5 {
				t.Fatalf("%+v %+v", rx.State(), tx.State())
			}
			if offer.echo(ctx, 0) {
				t.Fatal("listener survived completion")
			}
			_, err = rx.Receive(ctx, proto, "192.0.2.9", 0, 15, 5, 0)
			if err != nil {
				t.Fatal(err)
			}
			rx.Stop()
			for rx.State().Status != "stopped" && ctx.Err() == nil {
				time.Sleep(10 * time.Millisecond)
			}
			if ctx.Err() != nil {
				t.Fatal("stop failed")
			}
		})
	}
}

func TestPeerCommand(t *testing.T) {
	if err := PeerCommand(context.Background(), []string{"send", "invalid"}, &bytes.Buffer{}); err == nil {
		t.Fatal("accepted an invalid receiver code")
	}
	if os.Getenv("BP_ISOLATED_PEER_QA") != "1" {
		t.Skip("requires isolated test network with 192.0.2.9 assigned")
	}
	for _, proto := range []string{"tcp", "udp"} {
		t.Run(proto, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			var rx PeerCheck
			code, err := rx.Receive(ctx, proto, "192.0.2.9", 0, 15, 3, 0)
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := PeerCommand(ctx, []string{"send", code}, &output); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.String(), "3/3 verified") || rx.State().Received != 3 {
				t.Fatalf("unexpected result: %q, receiver: %+v", output.String(), rx.State())
			}
		})
	}
}
