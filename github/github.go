package github

import (
	"fmt"
	"net/http"
	"regexp"
)

var reGHVersionedReleaseDLURL = regexp.MustCompile(`^https:\/\/github\.com\/[^\/]+\/[^\/]+\/releases\/download\/([^\/]+)\/([^\/]+)$`)

type Repository struct {
	User string
	Repo string
}

type ReleaseAsset struct {
	Repository
	Filename string
}

type ReleaseAssetInfo struct {
	ReleaseAsset
	ResolvedVersion string
	DownloadUrl     string
}

// Gets github release artifact information.
func (asset ReleaseAsset) GetInfo(version string) (info ReleaseAssetInfo) {
	info.ReleaseAsset = asset
	url := fmt.Sprintf("https://github.com/%v/%v/releases/download/%v/%v", asset.User, asset.Repo, version, asset.Filename)
	info.ResolvedVersion = version
	info.DownloadUrl = url
	return
}

// Fetches github release artifact information for the latest release of the given asset.
func (asset ReleaseAsset) GetLatestInfo() (info ReleaseAssetInfo, err error) {
	info.ReleaseAsset = asset

	url := fmt.Sprintf("https://github.com/%v/%v/releases/latest/download/%v", asset.User, asset.Repo, asset.Filename)

	versionFromURL := func(url string) (version string, ok bool) {
		m := reGHVersionedReleaseDLURL.FindStringSubmatch(url)
		if m == nil {
			return "", false
		}
		return m[1], true
	}

	resp, err := (&http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}).Get(url)
	if err != nil {
		return ReleaseAssetInfo{}, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		return ReleaseAssetInfo{}, fmt.Errorf("invalid GitHub release asset URL \"%v\": expected status 302, but got %v", url, resp.Status)
	}

	loc, err := resp.Location()
	if err != nil {
		return ReleaseAssetInfo{}, err
	}
	if ver, ok := versionFromURL(loc.String()); ok {
		info.ResolvedVersion = ver
		info.DownloadUrl = loc.String()
		return
	} else {
		return ReleaseAssetInfo{}, fmt.Errorf("invalid GitHub release asset URL \"%v\": contains no version information", url)
	}
}
