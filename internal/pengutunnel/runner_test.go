package pengutunnel

import (
	"context"
	"testing"
)

func TestPenguLicenseCooldown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &redactedLog{key: "test-tunnel-secret", cancel: cancel}
	_, _ = log.Write([]byte("ERR license check failed: too many refused license checks - the license server is not answering this tunnel for a few minutes\n"))
	if !log.licenseCooldown || log.refused || ctx.Err() != nil {
		t.Fatal("expected a temporary license check failure without blocking the core's retries")
	}
	_, _ = log.Write([]byte("ERR license check failed: origin IP not licensed\n"))
	if log.licenseCooldown || !log.refused || ctx.Err() == nil {
		t.Fatal("expected an explicit license rejection to take priority")
	}
}

func TestPenguLicenseConnectivityFailureDoesNotStopRetries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &redactedLog{key: "test-tunnel-secret", cancel: cancel}
	_, _ = log.Write([]byte("ERR license check failed: cannot reach the license server: DNS is not answering (restarting)\n"))
	if !log.licenseUnreachable || log.licenseCooldown || log.refused || ctx.Err() != nil {
		t.Fatal("expected a licensing connectivity failure without treating it as rejection")
	}
}
