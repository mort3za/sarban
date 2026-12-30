package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestIsNewer(t *testing.T) {
	for _, c := range []struct {
		candidate, current string
		want               bool
	}{
		{"1.0.1", "1.0.0", true},
		{"1.10.0", "1.9.9", true},
		{"2.0.0", "1.9.9", true},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "1.0.1", false},
		{"", "1.0.0", false},
		{"1.1.0-beta", "1.0.0", false},
		{"1.0.0", "dev", false},
	} {
		if got := isNewer(c.candidate, c.current); got != c.want {
			t.Errorf("isNewer(%q, %q) = %v", c.candidate, c.current, got)
		}
	}
}

// fakeApp makes a signed app. The content tells the versions apart.
func fakeApp(t *testing.T, path, content string) {
	t.Helper()
	exe := filepath.Join(path, "Contents", "MacOS", "sarban")
	plist := `<plist version="1.0"><dict><key>CFBundleExecutable</key><string>sarban</string><key>CFBundleIdentifier</key><string>test.sarban</string></dict></plist>`
	for file, text := range map[string]string{exe: "#!/bin/sh\n# " + content, filepath.Join(path, "Contents", "Info.plist"): plist} {
		if err := writeFile(file, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := run("codesign", "--force", "--sign", "-", path); err != nil {
		t.Fatal(err)
	}
}

func TestUpdate(t *testing.T) {
	source := t.TempDir()
	fakeApp(t, filepath.Join(source, "Sarban.app"), "new")
	archive := filepath.Join(source, releaseFile)
	if err := run("ditto", "-c", "-k", "--keepParent", filepath.Join(source, "Sarban.app"), archive); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)

	for name, c := range map[string]struct {
		digest, want string
	}{
		"good download":    {hex.EncodeToString(sum[:]), "new"},
		"damaged download": {strings.Repeat("0", 64), "old"},
	} {
		t.Run(name, func(t *testing.T) {
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/zip" {
					w.Write(data)
					return
				}
				fmt.Fprintf(w, `{"tag_name":"v1.2.0","assets":[{"name":"other.zip","browser_download_url":"x","digest":"sha256:1"},{"name":%q,"browser_download_url":"%s/zip","digest":"sha256:%s"}]}`, releaseFile, srv.URL, c.digest)
			}))
			defer srv.Close()
			r, err := latestRelease(context.Background(), srv.URL)
			if err != nil || r.Version != "1.2.0" {
				t.Fatalf("got %v, %v", r, err)
			}

			place := t.TempDir()
			bundle := filepath.Join(place, "My Sarban.app")
			fakeApp(t, bundle, "old")
			if err := unix.Setxattr(bundle, "com.apple.quarantine", []byte("0081;0;Browser;"), 0); err != nil {
				t.Fatal(err)
			}
			before, _ := os.Stat(bundle)
			if err := r.install(context.Background(), bundle); (err == nil) != (c.want == "new") {
				t.Error(err)
			}
			got, err := os.ReadFile(filepath.Join(bundle, "Contents", "MacOS", "sarban"))
			if err != nil || !strings.HasSuffix(string(got), c.want) {
				t.Errorf("the app is %q, %v; want %s", got, err, c.want)
			}
			if after, _ := os.Stat(bundle); !os.SameFile(before, after) {
				t.Error("the app has a new folder, so the Dock shows a second icon")
			}
			if err := run("codesign", "--verify", "--deep", "--strict", bundle); err != nil {
				t.Error(err)
			}
			if _, err := unix.Getxattr(bundle, "com.apple.quarantine", nil); (err != nil) != (c.want == "new") {
				t.Errorf("quarantine: %v", err)
			}
			if rest, _ := os.ReadDir(place); len(rest) != 1 {
				t.Errorf("the update left files: %v", rest)
			}
		})
	}
}

func TestLatestReleaseWithoutUpdate(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		body   string
		fails  bool
	}{
		"no release yet":     {404, `{}`, false},
		"release has no app": {200, `{"tag_name":"v2.0.0","assets":[]}`, true},
		"too many requests":  {403, `{}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.status)
				io.WriteString(w, c.body)
			}))
			defer srv.Close()
			if r, err := latestRelease(context.Background(), srv.URL); r.Version != "" || (err != nil) != c.fails {
				t.Errorf("got %v, %v", r, err)
			}
		})
	}
}
