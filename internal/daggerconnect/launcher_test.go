package daggerconnect

import (
	"bytes"
	"strings"
	"testing"
)

func TestLicenseRedactorBoundsMemoryAndRedactsSplitSecret(t *testing.T) {
	secret := "DC-LICENSE-SECRET-VALUE-123456"
	var out bytes.Buffer
	r := &licenseRedactor{out: &out, secret: []byte(secret)}
	chunk := strings.Repeat("x", maxLicenseLogPending-8) + secret + strings.Repeat("y", 64*1024)
	if n, err := r.Write([]byte(chunk)); err != nil || n != len(chunk) {
		t.Fatalf("Write failed: %d %v", n, err)
	}
	if len(r.pending) > maxLicenseLogPending {
		t.Fatalf("pending buffer exceeded bound: %d > %d", len(r.pending), maxLicenseLogPending)
	}
	r.Flush()
	if len(r.pending) != 0 {
		t.Fatalf("expected empty pending buffer after Flush, got %d", len(r.pending))
	}
	if strings.Contains(out.String(), secret) {
		t.Fatal("license secret leaked across bounded flush")
	}
	if !strings.Contains(out.String(), "[redacted]") {
		t.Fatal("expected redacted marker in output")
	}
}
