package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
	"unityperf/internal/adbforward"
)

const wechatRoot = "/sdcard/Android/data/com.tencent.mm/MicroMsg"
const miniRoot = wechatRoot + "/wxanewfiles"
const logPreviewLimit = 65536

type LogFileEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Modified  int64  `json:"modified"`
	Directory bool   `json:"directory"`
}

type LogDirectory struct {
	Path    string         `json:"path"`
	Parent  string         `json:"parent"`
	Entries []LogFileEntry `json:"entries"`
}

type LogCopyResult struct {
	FirstPath string `json:"firstPath"`
	Count     int    `json:"count"`
}

func (p *PerfService) logRunner(serial string) (adbforward.Runner, error) {
	if strings.TrimSpace(serial) == "" {
		return nil, errors.New("请先选择已授权的 Android 设备")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.adbRun, nil
}

func validLogPath(s string) bool {
	if !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 || path.Clean(s) != s {
		return false
	}
	for _, base := range []string{"/sdcard", "/storage/emulated/0", "/data/local/tmp"} {
		if s == base || strings.HasPrefix(s, base+"/") {
			return true
		}
	}
	return false
}

// adb shell interprets a command string on Android. Quote all path operands,
// including names supplied by the handset itself.
func logArg(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

func listLogDirectory(ctx context.Context, run adbforward.Runner, serial, dir string) (LogDirectory, error) {
	var result LogDirectory
	dir = strings.TrimRight(dir, "/")
	if !validLogPath(dir) {
		return result, errors.New("请输入 /sdcard、/storage/emulated/0 或 /data/local/tmp 下的完整目录")
	}
	result.Path = dir
	if parent := path.Dir(dir); validLogPath(parent) {
		result.Parent = parent
	}
	// Use one remote command, independent of Android's locale and 'ls' columns.
	cmd := "cd " + logArg(dir) + " && find . -mindepth 1 -maxdepth 1 -exec stat -c '%f %s %Y %n' {} +"
	out, err := run(ctx, "-s", serial, "shell", cmd)
	if err != nil {
		return result, fmt.Errorf("无法读取 %s，请检查设备授权和目录权限：%w", dir, err)
	}
	result.Entries = []LogFileEntry{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.SplitN(strings.TrimSuffix(line, "\r"), " ", 4)
		if len(fields) != 4 || !strings.HasPrefix(fields[3], "./") {
			continue
		}
		mode, e1 := strconv.ParseUint(fields[0], 16, 32)
		size, e2 := strconv.ParseInt(fields[1], 10, 64)
		stamp, e3 := strconv.ParseInt(fields[2], 10, 64)
		name := strings.TrimPrefix(fields[3], "./")
		full := dir + "/" + name
		if e1 != nil || e2 != nil || e3 != nil || size < 0 || strings.Contains(name, "/") || !validLogPath(full) {
			continue
		}
		kind := mode & 0170000
		if kind != 0100000 && kind != 0040000 {
			continue
		}
		result.Entries = append(result.Entries, LogFileEntry{Name: name, Path: full, Modified: stamp * 1000, Size: size, Directory: kind == 0040000})
	}
	if len(result.Entries) == 0 && strings.TrimSpace(out) != "" {
		return result, errors.New("无法解析此设备的文件清单，请检查 Android 目录权限")
	}
	return result, nil
}

func (p *PerfService) BrowseAndroidLogs(serial, source, location string) (LogDirectory, error) {
	var dir LogDirectory
	run, err := p.logRunner(serial)
	if err != nil {
		return dir, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	var candidates []string
	switch source {
	case "wechat":
		candidates = []string{wechatRoot + "/xlog", "/sdcard/tencent/MicroMsg/xlog", wechatRoot + "/log"}
	case "mini":
		// There may be several WeChat profiles, each with extensionless log1/log2.
		out, e := run(ctx, "-s", serial, "shell", "cd "+logArg(miniRoot)+" && find . -mindepth 2 -maxdepth 2 -type d -name miniprogramLog -print")
		if e != nil {
			return dir, fmt.Errorf("无法查找微信小程序日志：%w", e)
		}
		dir.Path = miniRoot
		dir.Parent = wechatRoot
		dir.Entries = []LogFileEntry{}
		for _, row := range strings.Split(out, "\n") {
			rel := strings.TrimPrefix(strings.TrimSuffix(row, "\r"), "./")
			if path.Base(rel) != "miniprogramLog" || strings.Count(rel, "/") != 1 {
				continue
			}
			sub, e := listLogDirectory(ctx, run, serial, miniRoot+"/"+rel)
			if e != nil {
				return dir, e
			}
			dir.Entries = append(dir.Entries, sub.Entries...)
		}
	case "app":
		pkg := adbforward.NormalizePackageID(location)
		if pkg == "" {
			pkg = adbforward.ForegroundPackage(run, serial)
		}
		if err := adbforward.ValidatePackageID(pkg); err != nil {
			return dir, err
		}
		base := "/sdcard/Android/data/" + pkg
		candidates = []string{base + "/files/log", base + "/files/logs", base + "/files/Log", base + "/files/Logs", base + "/log", base + "/logs", base + "/files"}
	case "folder":
		candidates = []string{strings.TrimSpace(location)}
	default:
		return dir, errors.New("未知的日志来源")
	}
	for _, candidate := range candidates {
		dir, err = listLogDirectory(ctx, run, serial, candidate)
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return dir, err
	}
	sort.Slice(dir.Entries, func(i, j int) bool {
		a, b := dir.Entries[i], dir.Entries[j]
		if a.Directory != b.Directory {
			return a.Directory
		}
		if a.Modified != b.Modified {
			return a.Modified > b.Modified
		}
		return a.Path < b.Path
	})
	return dir, nil
}

func (p *PerfService) PreviewAndroidLog(serial, remote string) (string, error) {
	run, err := p.logRunner(serial)
	if err != nil {
		return "", err
	}
	if !validLogPath(remote) {
		return "", errors.New("手机文件路径无效")
	}
	if strings.EqualFold(path.Ext(remote), ".xlog") {
		return "", errors.New("微信 XLOG 为二进制日志，请复制原文件")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	q := logArg(remote)
	text, err := run(ctx, "-s", serial, "shell", fmt.Sprintf("test -f %s && tail -c %d %s", q, logPreviewLimit, q))
	if err != nil {
		return "", fmt.Errorf("读取文件失败：%w", err)
	}
	if len(text) > logPreviewLimit {
		text = text[len(text)-logPreviewLimit:]
	}
	for len(text) > 0 && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}
	if strings.IndexByte(text, 0) >= 0 || !utf8.ValidString(text) {
		return "", errors.New("该文件不是 UTF-8 文本，请复制原文件")
	}
	return text, nil
}

// Only delete our own expired transfer directories. Keep copied files after
// the application exits so Explorer and chat clients can paste them later.
func expireLogCopies(root string, now time.Time) {
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "transfer-") {
			continue
		}
		info, err := entry.Info()
		if err == nil && now.Sub(info.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(filepath.Join(root, entry.Name()))
		}
	}
}

func localLogName(remote string, taken map[string]bool) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune("<>:\"/\\|?*", r) || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, path.Base(remote))
	name = strings.TrimRight(name, ". ")
	if name == "" {
		name = "log"
	}
	if !filepath.IsLocal(name) {
		name = "_" + name
	}
	suffix := filepath.Ext(name)
	stem := strings.TrimSuffix(name, suffix)
	for n := 2; taken[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s (%d)%s", stem, n, suffix)
	}
	taken[strings.ToLower(name)] = true
	return name
}

func (p *PerfService) CopyAndroidLogFiles(serial string, remotes []string) (LogCopyResult, error) {
	run, err := p.logRunner(serial)
	if err != nil {
		return LogCopyResult{}, err
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return LogCopyResult{}, err
	}
	if !p.logTransferMu.TryLock() {
		return LogCopyResult{}, errors.New("日志文件正在复制，请稍候")
	}
	defer p.logTransferMu.Unlock()
	return pullLogFiles(run, serial, remotes, filepath.Join(base, "unityperf", "log-copies"), copyFilesToClipboard)
}

func pullLogFiles(run adbforward.Runner, serial string, remotes []string, root string, put func([]string) error) (result LogCopyResult, err error) {
	if len(remotes) == 0 {
		return result, errors.New("请选择日志文件")
	}
	for _, remote := range remotes {
		if !validLogPath(remote) {
			return result, errors.New("手机文件路径无效")
		}
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return result, err
	}
	expireLogCopies(root, time.Now())
	dir, err := os.MkdirTemp(root, "transfer-")
	if err != nil {
		return result, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	names := make(map[string]bool)
	paths := make([]string, 0, len(remotes))
	for _, remote := range remotes {
		local := filepath.Join(dir, localLogName(remote, names))
		if filepath.Dir(local) != dir {
			return result, errors.New("日志文件名无效")
		}
		check, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		_, err = run(check, "-s", serial, "shell", "test -f "+logArg(remote)+" && test ! -L "+logArg(remote))
		cancel()
		if err != nil {
			return result, fmt.Errorf("无法读取 %s，请刷新文件列表：%w", path.Base(remote), err)
		}
		// adb pull writes the original bytes, including compressed or binary logs.
		transfer, stop := context.WithTimeout(context.Background(), 3*time.Minute)
		_, err = run(transfer, "-s", serial, "pull", remote, local)
		stop()
		if err != nil {
			return result, fmt.Errorf("下载 %s 失败：%w", path.Base(remote), err)
		}
		info, e := os.Lstat(local)
		if e != nil || !info.Mode().IsRegular() {
			return result, fmt.Errorf("下载 %s 后未找到本地文件", path.Base(remote))
		}
		paths = append(paths, local)
	}
	if err = put(paths); err != nil {
		return result, err
	}
	return LogCopyResult{FirstPath: paths[0], Count: len(paths)}, nil
}

// Local files are chosen explicitly with the native Windows picker.
func (p *PerfService) CopyLocalLogFiles() (LogCopyResult, error) {
	app := application.Get()
	if app == nil {
		return LogCopyResult{}, errors.New("请在桌面应用中选择文件")
	}
	paths, err := app.Dialog.OpenFile().SetTitle("选择电脑上的日志文件").CanChooseFiles(true).PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return LogCopyResult{}, err
	}
	if err = copyFilesToClipboard(paths); err != nil {
		return LogCopyResult{}, err
	}
	return LogCopyResult{FirstPath: paths[0], Count: len(paths)}, nil
}
