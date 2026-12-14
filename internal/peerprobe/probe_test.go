package peerprobe

import (
	"context"
	"testing"
)

func TestLatencyOnlyAfterAuthenticatedReply(t *testing.T) {
	port, err := NewPort()
	if err != nil {
		t.Fatal(err)
	}
	stop, err := Serve(port, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	ctx := context.Background()
	if d, ok := RoundTrip(ctx, port, "fixture"); !ok || d <= 0 {
		t.Fatal("no measured reply", d)
	}
	for _, key := range []string{"", "wrong"} {
		if d, ok := RoundTrip(ctx, port, key); ok || d != 0 {
			t.Fatal("trusted a local connection without proof")
		}
	}
	if !Verify(ctx, port, "fixture") {
		t.Fatal("existing verification failed")
	}
}
