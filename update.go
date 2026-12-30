package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/unix"
)

// Updates come from the GitHub releases. .github/workflows/release.yml makes them.

// build.sh sets the version of a release. A "dev" build does not look for updates.
var version = "dev"

var releaseURL = "https://api.github.com/repos/mort3za/sarban/releases/latest"

const (
	releaseFile      = "Sarban-macos.zip"
	checkUpdateEvery = 6 * time.Hour
)

type release struct {
	Version string
	URL     string
	SHA256  string
}

// latestRelease returns the newest release, or an empty one if there is none yet.
func latestRelease(ctx context.Context, url string) (release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	body, err := get(ctx, url)
	if errors.Is(err, errNotFound) {
		return release{}, nil
	}
	if err != nil {
		return release{}, err
	}
	defer body.Close()
	var r struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(body).Decode(&r); err != nil {
		return release{}, fmt.Errorf("could not read the release: %w", err)
	}
	for _, a := range r.Assets {
		if sum, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && a.Name == releaseFile {
			return release{strings.TrimPrefix(r.Tag, "v"), a.URL, sum}, nil
		}
	}
	return release{}, fmt.Errorf("the release %s has no app for the Mac", r.Tag)
}

var errNotFound = errors.New("not found")

func get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusOK {
		return res.Body, nil
	}
	res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	return nil, fmt.Errorf("GitHub answered: %s", res.Status)
}

// isNewer compares versions like 1.2.0. Any other text is never newer.
func isNewer(candidate, current string) bool {
	a, okA := versionParts(candidate)
	b, okB := versionParts(current)
	return okA && okB && slices.Compare(a, b) > 0
}

func versionParts(v string) ([]int, bool) {
	var parts []int
	for s := range strings.SplitSeq(v, ".") {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, false
		}
		parts = append(parts, n)
	}
	return parts, len(parts) == 3
}

// install downloads the release, checks it and puts it in the place of the app.
func (r release) install(ctx context.Context, bundle string) error {
	// The folder is next to the app, because the swap works only on the same disk.
	dir, err := os.MkdirTemp(filepath.Dir(bundle), ".sarban-update-*")
	if err != nil {
		return fmt.Errorf("could not write to the folder of the app: %w", err)
	}
	defer os.RemoveAll(dir) // after the swap, the old app is in it
	archive := filepath.Join(dir, releaseFile)
	if err := r.download(ctx, archive); err != nil {
		return err
	}
	if err := run("ditto", "-x", "-k", archive, dir); err != nil {
		return err
	}
	next := filepath.Join(dir, "Sarban.app")
	if err := run("codesign", "--verify", "--deep", "--strict", next); err != nil {
		return err
	}
	// Only the content: with a new folder, the Dock shows a second icon for the app.
	// One step, so there is always a complete app.
	if err := unix.RenamexNp(filepath.Join(next, "Contents"), filepath.Join(bundle, "Contents"), unix.RENAME_SWAP); err != nil {
		return fmt.Errorf("could not replace the app: %w", err)
	}
	// The folder can have the mark of the first download, and macOS would then check the
	// new content as a new app. The user already allowed Sarban, and the sum is correct.
	if err := unix.Removexattr(bundle, "com.apple.quarantine"); err != nil && !errors.Is(err, unix.ENOATTR) {
		log.Print("update: ", err)
	}
	return nil
}

func (r release) download(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	body, err := get(ctx, r.URL)
	if err != nil {
		return fmt.Errorf("could not download the update: %w", err)
	}
	defer body.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, sum), body)
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("could not download the update: %w", err)
	}
	if hex.EncodeToString(sum.Sum(nil)) != r.SHA256 {
		return errors.New("the download is damaged; try again")
	}
	return nil
}

// appBundle returns the path of the running app.
func appBundle() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if filepath.Ext(bundle) != ".app" {
		return "", errors.New("Sarban does not run as an app")
	}
	// macOS runs a new download from a read-only copy until the user moves it.
	if strings.Contains(bundle, "/AppTranslocation/") {
		return "", errors.New("move Sarban to the Applications folder and open it again; then it can update")
	}
	return bundle, nil
}

// openAfterExit opens the app when this process is gone: only one can run at a time.
func openAfterExit(bundle string) error {
	// -n, because macOS lists the old app as running for a moment after its end.
	cmd := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; exec open -n "$2"`, "sh", strconv.Itoa(os.Getpid()), bundle)
	// Its own session: launchd stops the group of an app that it started at login.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func (a *App) watchUpdates() {
	if version == "dev" {
		return
	}
	for ; ; time.Sleep(checkUpdateEvery) {
		if a.settings.Get().AutoUpdate {
			a.autoCheckUpdate()
		}
	}
}

func (a *App) autoCheckUpdate() {
	if _, err := a.CheckUpdate(); err != nil {
		log.Print("update: ", err)
	}
}

// CheckUpdate returns the version of the update, or an empty text if there is none.
func (a *App) CheckUpdate() (string, error) {
	r, err := latestRelease(a.ctx, releaseURL)
	if err != nil {
		return "", err
	}
	if !isNewer(r.Version, version) {
		r = release{}
	}
	a.mu.Lock()
	a.update = r
	a.mu.Unlock()
	runtime.EventsEmit(a.ctx, "update", r.Version)
	return r.Version, nil
}

// InstallUpdate installs the update that CheckUpdate found and starts the app again.
func (a *App) InstallUpdate() error {
	if !a.updating.TryLock() {
		return errors.New("the update is already running")
	}
	defer a.updating.Unlock()
	a.mu.Lock()
	r := a.update
	a.mu.Unlock()
	if r.Version == "" {
		return errors.New("there is no update")
	}
	bundle, err := appBundle()
	if err != nil {
		return err
	}
	if err := r.install(a.ctx, bundle); err != nil {
		return err
	}
	if err := openAfterExit(bundle); err != nil {
		return fmt.Errorf("the update is installed; quit Sarban and open it again: %w", err)
	}
	runtime.Quit(a.ctx)
	return nil
}
