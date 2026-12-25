package services

import (
	"bufio"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

const appVersion = "0.2.11"
const distribution = "https://raw.githubusercontent.com/chanpej/unityperf/"
const maxBinary = 128 << 20

var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

type updateManifest struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

const (
	UpdateProgressEventName = "perf:update-progress"

	// Nothing arrived for this long: the connection is gone. A slow download
	// that still makes progress is never cut off.
	updateStallLimit = 30 * time.Second
	updateCheckLimit = 20 * time.Second

	UpdateLatest    = "latest"
	UpdateAvailable = "available"
	UpdateInstalled = "installed" // Replaced on disk, active after a restart.
)

type UpdateInfo struct {
	State   string         `json:"state"`
	Current string         `json:"current"`
	Latest  string         `json:"latest"`
	Size    int64          `json:"size"` // 0 if unknown.
	Notes   []ReleaseNotes `json:"notes"`
}

// ReleaseNotes lists what one version changed.
type ReleaseNotes struct {
	Version string   `json:"version"`
	Items   []string `json:"items"`
}

type UpdateProgressEvent struct {
	Received int64 `json:"received"`
	Total    int64 `json:"total"` // 0 if unknown.
}

var errUpdateCanceled = errors.New("已取消更新")

type updateSource struct {
	client *http.Client
	base   string
}

func officialUpdates() updateSource { return updateSource{&http.Client{}, distribution} }

func updateTarget() (string, error) {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return "", errors.New("当前更新包适用于 Windows x64")
	}
	return os.Executable()
}

// CheckUpdate compares versions without changing anything.
func (p *PerfService) CheckUpdate() (UpdateInfo, error) {
	exe, err := updateTarget()
	if err != nil {
		return UpdateInfo{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), updateCheckLimit)
	defer cancel()
	return officialUpdates().check(ctx, exe, appVersion)
}

// InstallUpdate downloads the latest version, verifies it and replaces the
// program on disk. The running process is not affected.
func (p *PerfService) InstallUpdate() (UpdateInfo, error) {
	exe, err := updateTarget()
	if err != nil {
		return UpdateInfo{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.mu.Lock()
	if p.updateCancel != nil {
		p.mu.Unlock()
		return UpdateInfo{}, errors.New("正在下载更新")
	}
	p.updateCancel = cancel
	emit := p.emit
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.updateCancel = nil
		p.mu.Unlock()
	}()
	var last time.Time
	return officialUpdates().install(ctx, exe, appVersion, func(received, total int64) {
		if emit != nil && (received == total || time.Since(last) >= 100*time.Millisecond) {
			last = time.Now()
			emit(UpdateProgressEventName, UpdateProgressEvent{received, total})
		}
	})
}

// CancelUpdate stops a running download. The installed program is unchanged.
func (p *PerfService) CancelUpdate() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.updateCancel != nil {
		p.updateCancel()
	}
}

func (source updateSource) request(ctx context.Context, method, path string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, source.base+path, nil)
	if err != nil {
		return nil, err
	}
	response, err := source.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("无法连接 GitHub，请检查网络：%w", err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("GitHub 返回 %s", response.Status)
	}
	return response, nil
}

func (source updateSource) manifest(ctx context.Context) (updateManifest, error) {
	var release updateManifest
	response, err := source.request(ctx, http.MethodGet, "main/update.json")
	if err != nil {
		return release, err
	}
	defer response.Body.Close()
	if err = json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&release); err != nil {
		return release, fmt.Errorf("GitHub 更新清单无效：%w", err)
	}
	digest, err := hex.DecodeString(release.SHA256)
	if !releaseVersion.MatchString(release.Version) || err != nil || len(digest) != sha256.Size {
		return release, errors.New("GitHub 更新清单无效")
	}
	return release, nil
}

func newer(version1, version2 string) bool {
	return version.Compare("go"+version1, "go"+version2) > 0
}

func (source updateSource) check(ctx context.Context, target, current string) (UpdateInfo, error) {
	release, err := source.manifest(ctx)
	if err != nil {
		return UpdateInfo{}, err
	}
	info := UpdateInfo{State: UpdateLatest, Current: current, Latest: release.Version, Notes: []ReleaseNotes{}}
	if !newer(release.Version, current) {
		return info, nil
	}
	info.State = UpdateAvailable
	if digest, err := fileDigest(target); err == nil && strings.EqualFold(digest, release.SHA256) {
		info.State = UpdateInstalled
	}
	// Size and notes are a courtesy: an update is still offered without them.
	if response, err := source.request(ctx, http.MethodHead, "v"+release.Version+"/bin/unityperf.exe"); err == nil {
		response.Body.Close()
		info.Size = max(0, response.ContentLength)
	}
	if response, err := source.request(ctx, http.MethodGet, "v"+release.Version+"/README.md"); err == nil {
		info.Notes = parseReleaseNotes(io.LimitReader(response.Body, 1<<20), current, release.Version)
		response.Body.Close()
	}
	return info, nil
}

var markdownLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

// parseReleaseNotes reads the "## vX.Y.Z" lists after current up to latest.
func parseReleaseNotes(readme io.Reader, current, latest string) []ReleaseNotes {
	notes := []ReleaseNotes{}
	inside := false
	lines := bufio.NewScanner(readme)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if title, ok := strings.CutPrefix(line, "## "); ok {
			number, ok := strings.CutPrefix(title, "v")
			inside = ok && releaseVersion.MatchString(number) && newer(number, current) && !newer(number, latest)
			if inside {
				notes = append(notes, ReleaseNotes{Version: number, Items: []string{}})
			}
		} else if item, ok := strings.CutPrefix(line, "- "); ok && inside {
			item = markdownLink.ReplaceAllString(item, "$1")
			last := &notes[len(notes)-1]
			last.Items = append(last.Items, strings.NewReplacer("**", "", "`", "").Replace(item))
		}
	}
	return notes
}

func fileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (source updateSource) install(ctx context.Context, target, current string, progress func(received, total int64)) (UpdateInfo, error) {
	manifestCtx, cancel := context.WithTimeout(ctx, updateCheckLimit)
	release, err := source.manifest(manifestCtx)
	cancel()
	if ctx.Err() != nil {
		return UpdateInfo{}, errUpdateCanceled
	}
	if err != nil {
		return UpdateInfo{}, err
	}
	info := UpdateInfo{State: UpdateLatest, Current: current, Latest: release.Version, Notes: []ReleaseNotes{}}
	if !newer(release.Version, current) {
		return info, nil
	}
	info.State = UpdateInstalled
	unlock, err := lockUpdate(target)
	if err != nil {
		return UpdateInfo{}, err
	}
	defer unlock()
	digest, err := fileDigest(target)
	if err != nil {
		return UpdateInfo{}, err
	}
	if strings.EqualFold(digest, release.SHA256) {
		return info, nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".unityperf-update-*.exe")
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("无法写入程序所在文件夹，请检查权限：%w", err)
	}
	defer os.Remove(tmp.Name())
	info.Size, err = source.download(ctx, release, tmp, progress)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return UpdateInfo{}, err
	}
	if err := replaceProgram(tmp.Name(), target); err != nil {
		return UpdateInfo{}, err
	}
	return info, nil
}

// download writes the program to out and checks its digest.
func (source updateSource) download(ctx context.Context, release updateManifest, out io.Writer, progress func(received, total int64)) (int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool
	watchdog := time.AfterFunc(updateStallLimit, func() { stalled.Store(true); cancel() })
	defer watchdog.Stop()
	explain := func(err error) error {
		if stalled.Load() {
			return fmt.Errorf("下载中断：%d 秒没有收到数据，请检查网络后重试", int(updateStallLimit.Seconds()))
		}
		if ctx.Err() != nil {
			return errUpdateCanceled
		}
		return err
	}
	response, err := source.request(ctx, http.MethodGet, "v"+release.Version+"/bin/unityperf.exe")
	if err != nil {
		return 0, explain(err)
	}
	defer response.Body.Close()
	total := max(0, response.ContentLength)
	if total > maxBinary {
		return 0, errors.New("更新文件过大")
	}
	hash := sha256.New()
	var size int64
	buffer := make([]byte, 64<<10)
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			watchdog.Reset(updateStallLimit)
			if size += int64(n); size > maxBinary {
				return 0, errors.New("更新文件过大")
			}
			hash.Write(buffer[:n])
			if _, err := out.Write(buffer[:n]); err != nil {
				return 0, fmt.Errorf("无法保存更新文件：%w", err)
			}
			if progress != nil {
				progress(size, max(total, 0))
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return 0, explain(fmt.Errorf("下载失败：%w", readErr))
		}
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), release.SHA256) {
		return 0, errors.New("更新文件校验失败，请稍后重试")
	}
	return size, nil
}

func replaceProgram(from, target string) error {
	image, err := pe.Open(from)
	if err != nil {
		return fmt.Errorf("无效的 Windows 更新文件：%w", err)
	}
	machine := image.Machine
	image.Close()
	if machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return errors.New("更新文件架构不匹配")
	}
	backup := target + ".update-old"
	if err = os.Remove(backup); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("请退出旧版本后重试：%w", err)
	}
	if err = os.Rename(target, backup); err != nil {
		return err
	}
	if err = os.Rename(from, target); err != nil {
		if restore := os.Rename(backup, target); restore != nil {
			return fmt.Errorf("替换失败 %v，旧版本保存在 %s：%w", err, backup, restore)
		}
		return err
	}
	// Windows may retain the running image until its process exits.
	_ = os.Remove(backup)
	return nil
}
