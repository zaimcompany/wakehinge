package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

const (
	latestEndpoint = "https://api.github.com/repos/zaimcompany/wakehinge/releases/latest"
	releaseFiles   = "https://github.com/zaimcompany/wakehinge/releases/download/"
	maxPackageSize = 256 << 20
)

type releaseAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	State  string `json:"state"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

func (a releaseAsset) hash() string {
	return strings.ToLower(strings.TrimPrefix(a.Digest, "sha256:"))
}

func (a releaseAsset) valid(tag string) bool {
	raw, err := hex.DecodeString(a.hash())
	return err == nil && strings.HasPrefix(a.Digest, "sha256:") && len(raw) == sha256.Size &&
		a.URL == releaseFiles+tag+"/"+a.Name && a.State == "uploaded" &&
		a.Size > 0 && a.Size <= maxPackageSize
}

// GitHub serves asset bytes through signed links to its release CDN. Never
// follow an API redirect (a renamed repository could have a different owner).
func allowRedirect(req *http.Request, via []*http.Request) error {
	host := req.URL.Host
	assetHost := host == "release-assets.githubusercontent.com" || host == "objects.githubusercontent.com" || host == "github-releases.githubusercontent.com"
	if len(via) >= 5 || len(via) == 0 || via[0].URL.Host != "github.com" || !assetHost ||
		req.URL.Scheme != "https" || req.URL.User != nil {
		return http.ErrUseLastResponse
	}
	return nil
}

func (m *Manager) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "WakeHinge-Update")
	return m.client.Do(req)
}

func (m *Manager) checkRelease(ctx context.Context, current string) (Status, releaseAsset, error) {
	s := Status{Current: current}
	var empty releaseAsset
	installed, err := versionNumbers(current)
	if err != nil {
		return s, empty, err
	}
	resp, err := m.get(ctx, latestEndpoint, "application/vnd.github+json")
	if err != nil {
		return s, empty, errors.New("GitHub’a ulaşılamadı. İnternet bağlantını kontrol edip tekrar dene.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		s.State, s.Message = "unpublished", "GitHub’da erişilebilir bir kararlı sürüm henüz yok."
		return s, empty, nil
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
		return s, empty, errors.New("GitHub isteği sınırlandırdı veya reddetti. Daha sonra tekrar dene.")
	}
	if resp.StatusCode != http.StatusOK {
		return s, empty, errors.New("GitHub sürüm denetimini tamamlayamadı. Tekrar dene.")
	}
	const maxMetadata = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadata+1))
	var release struct {
		Tag        string         `json:"tag_name"`
		Draft      bool           `json:"draft"`
		Prerelease bool           `json:"prerelease"`
		Assets     []releaseAsset `json:"assets"`
	}
	if err != nil || len(body) > maxMetadata || json.Unmarshal(body, &release) != nil {
		return s, empty, errors.New("GitHub sürüm bilgisi okunamadı.")
	}
	if release.Draft || release.Prerelease {
		s.State, s.Message = "unpublished", "GitHub’da yayımlanmış kararlı sürüm bulunamadı."
		return s, empty, nil
	}
	v, hasPrefix := strings.CutPrefix(release.Tag, "v")
	latest, err := versionNumbers(v)
	if !hasPrefix || err != nil {
		return s, empty, errors.New("GitHub sürüm etiketi desteklenmiyor.")
	}
	s.Latest = v
	if !newer(latest, installed) {
		s.State, s.Message = "current", "Daha yeni bir kararlı sürüm yok."
		return s, empty, nil
	}
	target := packageName(v, m.osName, m.arch, m.executable)
	for _, asset := range release.Assets {
		if target != "" && asset.Name == target && asset.valid(release.Tag) {
			s.State, s.Message = "available", "WakeHinge "+v+" sürümü kullanılabilir."
			return s, asset, nil
		}
	}
	return s, empty, errors.New("Bu cihaz için doğrulanabilir bir güncelleme paketi bulunamadı.")
}
