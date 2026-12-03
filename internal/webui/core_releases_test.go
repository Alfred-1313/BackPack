package webui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestCoreReleaseCatalogListsInstallableOlderVersions(t *testing.T) {
	const releasesJSON = `[
		{"tag_name":"v2.0.0"},
		{"tag_name":"v1.9.0","draft":true},
		{"tag_name":"v1.8.0","prerelease":true},
		{"tag_name":"v1.7.0","assets":[{"name":"core-v1.7.0-arm64.zip"},{"name":"SHA256SUMS"},{"name":"SHA256SUMS.sig"}]},
		{"tag_name":"v1.6.0","assets":[{"name":"core-v1.6.0-amd64.zip"},{"name":"SHA256SUMS"}]},
		{"tag_name":"v1.5.0","assets":[{"name":"core-v1.5.0-amd64.zip"},{"name":"SHA256SUMS"},{"name":"SHA256SUMS.sig"}]}
	]`
	var releases []catalogRelease
	if err := json.Unmarshal([]byte(releasesJSON), &releases); err != nil {
		t.Fatal(err)
	}
	check := releaseCoreCheck{Latest: "v2.0.0", Asset: "core-v2.0.0-amd64.zip"}
	got := matchingCoreVersions(releases, check, func(tag string) string {
		if strings.HasPrefix(tag, "v") {
			return "test command"
		}
		return ""
	})
	if want := []string{"v1.5.0"}; !slices.Equal(got, want) {
		t.Fatalf("versions = %v, want %v", got, want)
	}
}
