package manage

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
)

const releaseTokenPrefix = "backpack-release://1/"

var (
	stableReleaseTag = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){2,3}$`)
	releaseDigest    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type releasePin struct {
	tag      string
	manifest string
}

func (p releasePin) token() string {
	return releaseTokenPrefix + p.tag + "/" + p.manifest
}

func parseReleaseToken(token string) (releasePin, error) {
	raw, ok := strings.CutPrefix(token, releaseTokenPrefix)
	tag, digest, found := strings.Cut(raw, "/")
	if !ok || !found || !stableReleaseTag.MatchString(tag) || !releaseDigest.MatchString(digest) {
		return releasePin{}, errors.New("invalid BackPack release token")
	}
	return releasePin{tag: tag, manifest: digest}, nil
}

type UpdateReleases struct {
	Current string   `json:"current"`
	Tags    []string `json:"tags"`
	More    bool     `json:"more"`
}

// ListUpdateReleases lists published stable releases with the required assets.
// The updater verifies the actual files independently before installing.
func ListUpdateReleases(ctx context.Context, page int) (UpdateReleases, error) {
	const pageSize = 25
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases?per_page=%d&page=%d",
		app.RepoOwner, app.RepoName, pageSize, page)
	var lastErr error = errors.New("no download route")
	for _, s := range releaseSources(ctx, 10*time.Second) {
		resp, err := s.get(ctx, url)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusOK {
			out, err := readUpdateReleases(resp.Body, app.AssetName(), app.Version)
			resp.Body.Close()
			if err == nil {
				out.More = strings.Contains(resp.Header.Get("Link"), `rel="next"`)
				return out, nil
			}
			lastErr = err
		} else {
			resp.Body.Close()
			lastErr = fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
		}
	}
	return UpdateReleases{}, fmt.Errorf("could not load BackPack releases: %w", lastErr)
}

func readUpdateReleases(r io.Reader, asset, current string) (UpdateReleases, error) {
	var releases []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 2<<20)).Decode(&releases); err != nil {
		return UpdateReleases{}, err
	}
	out := UpdateReleases{Current: current, Tags: []string{}}
	for _, release := range releases {
		if release.Draft || release.Prerelease || !stableReleaseTag.MatchString(release.Tag) {
			continue
		}
		var archive, sums, signature bool
		for _, a := range release.Assets {
			if a.State != "uploaded" {
				continue
			}
			switch a.Name {
			case asset:
				archive = true
			case "SHA256SUMS":
				sums = true
			case sigAssetName:
				signature = true
			}
		}
		if archive && sums && signature {
			out.Tags = append(out.Tags, release.Tag)
		}
	}
	slices.SortFunc(out.Tags, func(a, b string) int {
		if newerVersion(a, b) {
			return -1
		}
		if newerVersion(b, a) {
			return 1
		}
		return strings.Compare(a, b)
	})
	out.Tags = slices.Compact(out.Tags)
	return out, nil
}

func (p releasePin) verifyManifest(sums []byte) error {
	if p.manifest != "" && fmt.Sprintf("%x", sha256.Sum256(sums)) != p.manifest {
		return fmt.Errorf("release %s does not match the token's signed checksum file", p.tag)
	}
	return nil
}

// ApplyRelease installs a specific stable release and returns its public
// version pin only after the verified binary is in place and health checks pass.
func ApplyRelease(tag string, logf func(string)) (string, error) {
	var installed releasePin
	_, err := applyRelease(releasePin{tag: tag}, &installed, updateReporter{log: logf})
	if err != nil {
		return "", err
	}
	return installed.token(), nil
}
