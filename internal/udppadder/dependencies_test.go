package udppadder

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestRuntimePackagesIncludeTheOriginalCoresSharedLibraries(t *testing.T) {
	for _, tc := range []struct{ manager, queue, link string }{
		{"apt-get", "libnetfilter-queue1", "libnfnetlink0"}, {"dnf", "libnetfilter_queue", "libnfnetlink"}, {"yum", "libnetfilter_queue", "libnfnetlink"},
	} {
		packages := runtimePackages(tc.manager)
		if !slices.Contains(packages, tc.queue) || !slices.Contains(packages, tc.link) || !slices.Contains(packages, "nftables") {
			t.Fatalf("incomplete %s runtime: %v", tc.manager, packages)
		}
	}
	if runtimePackages("unknown") != nil {
		t.Fatal("unexpected package manager")
	}
}

func TestRuntimePreparationHonorsCancellation(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := EnsureRuntime(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled runtime install: %v", err)
	}
}
