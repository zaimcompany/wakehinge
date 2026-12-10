package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(code int, b []byte) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b))}
}

func testRelease(data []byte) (releaseAsset, []byte) {
	const name = "wakehinge-0.10.0-macos-arm64.zip"
	asset := releaseAsset{
		Name: name, State: "uploaded", URL: releaseFiles + "v0.10.0/" + name,
		Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data)),
	}
	body, _ := json.Marshal(map[string]any{"tag_name": "v0.10.0", "assets": []releaseAsset{asset}})
	return asset, body
}

func newTestManager(t *testing.T, current string, transport transportFunc) *Manager {
	t.Helper()
	m := New(current, "")
	m.osName, m.arch = "darwin", "arm64"
	m.downloadDir = filepath.Join(t.TempDir(), "Downloads", "WakeHinge")
	m.client.Transport = transport
	t.Cleanup(m.cancel)
	return m
}

func TestLatestReleaseAndVerifiedDownload(t *testing.T) {
	good := []byte("verified release bytes")
	asset, release := testRelease(good)
	var downloads atomic.Int32
	m := newTestManager(t, "0.9.12", func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.Header.Get("Authorization") != "" || req.Header.Get("X-WakeHinge-Panel") != "" {
			t.Error("unexpected request or credentials")
		}
		switch req.URL.String() {
		case latestEndpoint:
			return response(200, release), nil
		case asset.URL:
			if downloads.Add(1) == 1 {
				return response(200, bytes.Repeat([]byte("x"), len(good))), nil
			}
			return response(200, good), nil
		default:
			return nil, fmt.Errorf("unexpected URL %s", req.URL.Host)
		}
	})
	if first := m.Check(); first.State != "checking" {
		t.Fatal(first)
	}
	m.work.Wait()
	if s := m.Snapshot(); s.State != "available" || s.Latest != "0.10.0" || s.Current != "0.9.12" || downloads.Load() != 0 {
		t.Fatalf("after check: %+v, downloads: %d", s, downloads.Load())
	}
	m.Download()
	m.work.Wait()
	if s := m.Snapshot(); s.State != "error" || s.Latest == "" || s.Path != "" || !strings.Contains(s.Message, "SHA-256") {
		t.Fatalf("failed integrity check: %+v", s)
	}
	files, err := os.ReadDir(m.downloadDir)
	if err != nil || len(files) != 0 {
		t.Fatalf("unverified bytes left on disk: %v, %v", files, err)
	}
	m.Download()
	m.work.Wait()
	s := m.Snapshot()
	if s.State != "ready" || s.Path != filepath.Join(m.downloadDir, asset.Name) || s.SHA256 != asset.hash() {
		t.Fatalf("verified retry: %+v", s)
	}
	if saved, err := os.ReadFile(s.Path); err != nil || !bytes.Equal(saved, good) {
		t.Fatal("saved file differs", err)
	}
	m.Download()
	m.work.Wait()
	if downloads.Load() != 2 || m.Snapshot().State != "ready" {
		t.Fatal("valid cache should be reused")
	}
	if err := os.WriteFile(s.Path, bytes.Repeat([]byte("x"), len(good)), 0600); err != nil {
		t.Fatal(err)
	}
	m.Download()
	m.work.Wait()
	if saved, err := os.ReadFile(s.Path); err != nil || !bytes.Equal(saved, good) || downloads.Load() != 3 {
		t.Fatal("altered cache must be replaced with verified bytes", err)
	}
}

func TestCheckReleaseOutcomes(t *testing.T) {
	asset, _ := testRelease([]byte("release"))
	malformed, _ := json.Marshal(map[string]any{"tag_name": "v0.10.0", "assets": []releaseAsset{{
		Name: asset.Name, URL: "https://example.org/package", Digest: asset.Digest, Size: asset.Size, State: "uploaded",
	}}})
	for _, tc := range []struct {
		name        string
		code        int
		body, state string
	}{
		{"unpublished", 404, "", "unpublished"},
		{"rate limited", 429, "", "error"},
		{"server error", 500, "", "error"},
		{"offline", 0, "", "error"},
		{"same version", 200, `{"tag_name":"v0.9.12"}`, "current"},
		{"installed ahead", 200, `{"tag_name":"v0.9.9"}`, "current"},
		{"draft", 200, `{"tag_name":"v2.0.0","draft":true}`, "unpublished"},
		{"prerelease", 200, `{"tag_name":"v2.0.0","prerelease":true}`, "unpublished"},
		{"wrong tag", 200, `{"tag_name":"2.0.0"}`, "error"},
		{"missing target", 200, `{"tag_name":"v2.0.0","assets":[]}`, "error"},
		{"foreign download URL", 200, string(malformed), "error"},
		{"invalid metadata", 200, "{}", "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestManager(t, "0.9.12", func(*http.Request) (*http.Response, error) {
				if tc.code == 0 {
					return nil, errors.New("offline")
				}
				return response(tc.code, []byte(tc.body)), nil
			})
			m.Check()
			m.work.Wait()
			s := m.Snapshot()
			if s.State != tc.state || s.Path != "" || m.Download().State != tc.state {
				t.Fatalf("got %+v, want %s", s, tc.state)
			}
		})
	}
}

func TestRunCoalescesChecksAndCancelsInFlightRequest(t *testing.T) {
	started := make(chan struct{})
	var calls atomic.Int32
	m := newTestManager(t, "0.1.0", func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan struct{})
	go func() { m.Run(ctx); close(stopped) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("automatic check did not start")
	}
	if m.Check().State != "checking" || m.Download().State != "checking" {
		t.Fatal("concurrent request should reuse active check")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("did not cancel active transfer")
	}
	if calls.Load() != 1 {
		t.Fatalf("made %d checks", calls.Load())
	}
}

func TestSelectPackageForInstallation(t *testing.T) {
	for _, tc := range []struct{ system, arch, path, want string }{
		{"darwin", "amd64", "", "wakehinge-1.2.3-macos-amd64.zip"},
		{"darwin", "arm64", "", "wakehinge-1.2.3-macos-arm64.zip"},
		{"windows", "amd64", "", "wakehinge-1.2.3-windows-amd64.zip"},
		{"windows", "arm64", "", "wakehinge-1.2.3-windows-arm64.zip"},
		{"linux", "amd64", "/usr/bin/wakehinge", "wakehinge_1.2.3_amd64.deb"},
		{"linux", "arm64", "/usr/bin/wakehinge", "wakehinge_1.2.3_arm64.deb"},
		{"linux", "amd64", "/opt/wakehinge", "wakehinge-1.2.3-linux-amd64.tar.gz"},
		{"linux", "arm64", "/opt/wakehinge", "wakehinge-1.2.3-linux-arm64.tar.gz"},
		{"darwin", "386", "", ""},
	} {
		if got := packageName("1.2.3", tc.system, tc.arch, tc.path); got != tc.want {
			t.Errorf("%s/%s (%s): %s", tc.system, tc.arch, tc.path, got)
		}
	}
}

func TestStableVersionRules(t *testing.T) {
	for _, s := range []string{"", "1.2", "01.2.3", "1.2.3-rc1", "1.+2.3", "1.2.3+nightly", "1.2.3/other"} {
		if _, err := versionNumbers(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestAssetRedirectPolicy(t *testing.T) {
	first, _ := http.NewRequest(http.MethodGet, releaseFiles+"v1.0.0/sample", nil)
	for _, tc := range []struct {
		target string
		ok     bool
	}{
		{"https://release-assets.githubusercontent.com/file", true},
		{"https://objects.githubusercontent.com/file", true},
		{"http://release-assets.githubusercontent.com/file", false},
		{"https://github.com/another/repo", false},
		{"https://example.org/file", false},
		{"https://release-assets.githubusercontent.com:8080/file", false},
		{"https://user@release-assets.githubusercontent.com/file", false},
	} {
		u, err := url.Parse(tc.target)
		if err != nil {
			t.Fatal(err)
		}
		req := &http.Request{URL: u}
		if got := allowRedirect(req, []*http.Request{first}); (got == nil) != tc.ok {
			t.Errorf("%s: %v", tc.target, got)
		}
	}
}
