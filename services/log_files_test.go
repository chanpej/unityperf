package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unityperf/internal/adbforward"
)

func TestLogSources(t *testing.T) {
	svc := NewPerfService()
	defer svc.ServiceShutdown()
	svc.adbRun = func(_ context.Context, args ...string) (string, error) {
		if args[1] != "phone" {
			t.Fatal("serial not used")
		}
		cmd := args[len(args)-1]
		switch {
		case strings.Contains(cmd, "-name miniprogramLog"):
			return "./abc/miniprogramLog\n./def/miniprogramLog", nil
		case strings.Contains(cmd, "miniprogramLog"):
			return "81b0 2 10 ./log1", nil
		case strings.Contains(cmd, "/xlog"):
			return "81b0 16 3 ./A.xlog\n81b0 48 5 ./微信 B.xlog\n41f9 0 2 ./old\na1ff 42 4 ./symlink", nil
		case cmd == "activities":
			return "mResumedActivity: ActivityRecord{xyz u0 com.company.game/.Game t91}", nil
		case strings.Contains(cmd, "/com.company.game/files/log'"):
			return "81b0 15 30 ./app.log", nil
		}
		return "", errors.New("unexpected call")
	}
	mini, err := svc.BrowseAndroidLogs("phone", "mini", "")
	if err != nil || len(mini.Entries) != 2 || mini.Entries[0].Path == mini.Entries[1].Path {
		t.Fatal(mini, err)
	}
	wx, err := svc.BrowseAndroidLogs("phone", "wechat", "")
	if err != nil || len(wx.Entries) != 3 || !wx.Entries[0].Directory || wx.Entries[1].Name != "微信 B.xlog" || wx.Entries[1].Modified != 5000 {
		t.Fatal(wx, err)
	}
	app, err := svc.BrowseAndroidLogs("phone", "app", "")
	if err != nil || len(app.Entries) != 1 || app.Entries[0].Name != "app.log" {
		t.Fatal(app, err)
	}
}
func TestLogPathAndPreview(t *testing.T) {
	svc := NewPerfService()
	defer svc.ServiceShutdown()
	svc.adbRun = func(_ context.Context, args ...string) (string, error) {
		cmd := args[len(args)-1]
		if !strings.Contains(cmd, "tail -c 65536") || !strings.Contains(cmd, "a'\"'\"'b") {
			t.Fatal(cmd)
		}
		return "日志正文", nil
	}
	for _, bad := range []string{"", "/private", "/sdcard2/files", "/sdcard/a/../b", "/sdcard/./abc", "/sdcard/a\n.txt"} {
		if _, err := svc.BrowseAndroidLogs("phone", "folder", bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, err := svc.PreviewAndroidLog("phone", "/sdcard/game.xlog"); err == nil {
		t.Fatal("binary preview")
	}
	if s, err := svc.PreviewAndroidLog("phone", "/sdcard/a'b.txt"); err != nil || s != "日志正文" {
		t.Fatal(s, err)
	}
}
func TestLogCopyAtomicAndDistinct(t *testing.T) {
	dir := t.TempDir()
	fail := false
	run := func(_ context.Context, args ...string) (string, error) {
		if args[2] == "shell" {
			return "", nil
		}
		if fail && strings.Contains(args[3], "two/") {
			return "", errors.New("offline")
		}
		return "", os.WriteFile(args[4], []byte(args[3]), 0600)
	}
	files := []string{"/sdcard/one/log1", "/sdcard/two/log1"}
	count := 0
	put := func(names []string) error {
		count++
		if len(names) != 2 || filepath.Base(names[1]) != "log1 (2)" {
			t.Fatal(names)
		}
		for k, name := range names {
			body, err := os.ReadFile(name)
			if err != nil || string(body) != files[k] {
				t.Fatal(err)
			}
		}
		return nil
	}
	r, err := pullLogFiles(run, "phone", files, dir, put)
	if err != nil || r.Count != 2 || count != 1 {
		t.Fatal(r, err)
	}
	fail = true
	if _, err = pullLogFiles(run, "phone", files, dir, put); err == nil || count != 1 {
		t.Fatal("published partial batch")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatal("left failed downloads")
	}
	expireLogCopies(dir, time.Now().Add(25*time.Hour))
	if _, e := os.Stat(r.FirstPath); !os.IsNotExist(e) {
		t.Error("cache not expired")
	}
}

func TestLiveAndroidLogFolders(t *testing.T) {
	serial := os.Getenv("UNITYPERF_TEST_LOG_FILES")
	if serial == "" {
		t.Skip("requires a phone with WeChat and a foreground game")
	}
	svc := NewPerfService()
	defer svc.ServiceShutdown()
	for _, source := range []string{"wechat", "mini", "app"} {
		list, err := svc.BrowseAndroidLogs(serial, source, "")
		if err != nil || len(list.Entries) == 0 {
			t.Fatalf("%s: empty %v", source, err)
		}
		var files []string
		for _, item := range list.Entries {
			if item.Directory {
				continue
			}
			if source == "wechat" && !strings.HasSuffix(item.Name, ".xlog") {
				continue
			}
			files = append(files, item.Path)
			if source != "mini" || len(files) == 2 {
				break
			}
		}
		if len(files) == 0 {
			t.Fatal("no test files")
		}
		if source == "app" {
			body, err := svc.PreviewAndroidLog(serial, files[0])
			if err != nil || len(body) == 0 || len(body) > logPreviewLimit {
				t.Fatalf("invalid preview %d %v", len(body), err)
			}
			t.Logf("preview bytes=%d", len(body))
		}
		var total int64
		_, err = pullLogFiles(adbforward.DefaultRun, serial, files, t.TempDir(), func(paths []string) error {
			for j, local := range paths {
				data, err := os.Stat(local)
				if err != nil {
					return err
				}
				if data.Size() == 0 {
					t.Fatal("empty log")
				}
				if j > 0 && local == paths[0] {
					t.Fatal("name conflict")
				}
				total += data.Size()
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("source=%s entries=%d copied=%d bytes=%d", source, len(list.Entries), len(files), total)
	}
}
