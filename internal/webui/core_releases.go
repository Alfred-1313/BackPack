package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var coreCatalogClient = &http.Client{
	Timeout: 5 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type catalogRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
	} `json:"assets"`
}

func (core releaseCore) availableVersions(ctx context.Context, check releaseCoreCheck) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.github.com/repos/"+core.repo+"/releases?per_page=30", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := coreCatalogClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub release listing returned HTTP %d", resp.StatusCode)
	}
	var releases []catalogRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases); err != nil {
		return nil, err
	}
	return matchingCoreVersions(releases, check, core.command), nil
}

func matchingCoreVersions(releases []catalogRelease, check releaseCoreCheck, command func(string) string) []string {
	var versions []string
	seen := map[string]bool{check.Latest: true}
	for _, release := range releases {
		if release.Draft || release.Prerelease || seen[release.Tag] || command(release.Tag) == "" {
			continue
		}
		assets := make(map[string]bool, len(release.Assets))
		for _, asset := range release.Assets {
			assets[asset.Name] = true
		}
		required := strings.Split(strings.ReplaceAll(check.Asset, check.Latest, release.Tag), " and ")
		required = append(required, "SHA256SUMS", "SHA256SUMS.sig")
		found := true
		for _, name := range required {
			found = found && assets[name]
		}
		if found {
			versions = append(versions, release.Tag)
			seen[release.Tag] = true
		}
	}
	return versions
}
