package transportprobe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// PeerCommand runs a short ordinary TCP or UDP delivery check on the peer.
// The receiver's one-time code determines the endpoint and the test limits.
func PeerCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != "send" {
		return errors.New("usage: backpack peer-check send '<receiver-code>'")
	}
	var check PeerCheck
	if err := check.Send(ctx, args[1]); err != nil {
		return err
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		state := check.State()
		switch state.Status {
		case "passed":
			fmt.Fprintf(out, "Peer check passed: %d/%d verified, %.1f ms average RTT\n", state.Received, state.Count, state.AverageMS)
			return nil
		case "loss exceeded", "no reply", "stopped":
			return fmt.Errorf("peer check %s: %d/%d verified; check the receiver panel and firewall", state.Status, state.Received, state.Count)
		}
		select {
		case <-ctx.Done():
			check.Stop()
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
