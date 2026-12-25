package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestUpdateRunningImage(t *testing.T) {
	if os.Getenv("UNITYPERF_TEST_UPDATE_CHILD") == "1" {
		fmt.Print("R")
		io.Copy(io.Discard, os.Stdin)
		return
	}
	if runtime.GOOS != "windows" {
		t.Skip("Windows executable replacement")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "unityperf.exe")
	if err = os.WriteFile(target, old, 0755); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(target, "-test.run=^TestUpdateRunningImage$")
	child.Env = append(os.Environ(), "UNITYPERF_TEST_UPDATE_CHILD=1")
	input, _ := child.StdinPipe()
	out, _ := child.StdoutPipe()
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { input.Close(); child.Wait() }()
	if _, err = io.ReadFull(out, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	next := append(bytes.Clone(old), 1)
	digest := fmt.Sprintf("%x", sha256.Sum256(next))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/main/update.json":
			fmt.Fprintf(w, `{"version":"0.2.0","sha256":"%s"}`, digest)
		case "/v0.2.0/bin/unityperf.exe":
			w.Write(next)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	source := updateSource{srv.Client(), srv.URL + "/"}
	if _, err = source.install(t.Context(), target, "0.2.0", nil); err != nil {
		t.Fatal(err)
	}
	digest = fmt.Sprintf("%064d", 0)
	if _, err = source.install(t.Context(), target, "0.1.0", nil); err == nil {
		t.Fatal("accepted digest mismatch")
	}
	got, _ := os.ReadFile(target)
	if !bytes.Equal(got, old) {
		t.Fatal("old image changed on failure")
	}
	digest = fmt.Sprintf("%x", sha256.Sum256(next))
	if _, err = source.install(t.Context(), target, "0.1.0", nil); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(target)
	if !bytes.Equal(got, next) {
		t.Fatal("image not replaced")
	}
	if _, err = source.install(t.Context(), target, "0.1.0", nil); err != nil {
		t.Fatal(err)
	}
}

func TestCheckUpdateReportsVersionsAndNotes(t *testing.T) {
	target := filepath.Join(t.TempDir(), "unityperf.exe")
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, extras := fmt.Sprintf("%x", sha256.Sum256([]byte("new"))), true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/main/update.json":
			fmt.Fprintf(w, `{"version":"1.10.0","sha256":"%s"}`, digest)
		case extras && r.URL.Path == "/v1.10.0/bin/unityperf.exe" && r.Method == http.MethodHead:
			w.Header().Set("Content-Length", "12345")
		case extras && r.URL.Path == "/v1.10.0/README.md":
			fmt.Fprint(w, "# x\r\n- intro\r\n## v1.11.0\n- future\n## v1.10.0\n\n- Fix **a** in `b`, see [docs](doc/x.md)\n- Two\n## v1.9.0\n- Older\n## v1.8.0\n- Installed\n## Other\n- no")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	source := updateSource{srv.Client(), srv.URL + "/"}
	check := func(current string) UpdateInfo {
		t.Helper()
		info, err := source.check(t.Context(), target, current)
		if err != nil || info.Current != current || info.Latest != "1.10.0" {
			t.Fatalf("%+v, %v", info, err)
		}
		return info
	}
	want := []ReleaseNotes{{"1.10.0", []string{"Fix a in b, see docs", "Two"}}, {"1.9.0", []string{"Older"}}}
	if info := check("1.8.0"); info.State != UpdateAvailable || info.Size != 12345 || !reflect.DeepEqual(info.Notes, want) {
		t.Fatalf("%+v", info)
	}
	for _, current := range []string{"1.10.0", "2.0.0"} {
		if info := check(current); info.State != UpdateLatest || len(info.Notes) != 0 {
			t.Fatalf("%+v", info)
		}
	}
	extras = false // Missing extras must not hide the update.
	if info := check("1.8.0"); info.State != UpdateAvailable || info.Size != 0 || info.Notes == nil {
		t.Fatalf("%+v", info)
	}
	if err := os.WriteFile(target, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if info := check("1.8.0"); info.State != UpdateInstalled {
		t.Fatalf("%+v", info)
	}
	digest = "bad"
	if _, err := source.check(t.Context(), target, "1.8.0"); err == nil {
		t.Fatal("accepted an invalid manifest")
	}
}

func TestDownloadReportsProgressAndCancels(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789"), 30_000)
	release := updateManifest{Version: "1.0.0", SHA256: fmt.Sprintf("%x", sha256.Sum256(content))}
	hang := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(content)))
		w.Write(content[:100_000])
		w.(http.Flusher).Flush()
		if hang {
			<-r.Context().Done()
			return
		}
		w.Write(content[100_000:])
	}))
	defer srv.Close()
	source := updateSource{srv.Client(), srv.URL + "/"}
	var out bytes.Buffer
	var last int64
	size, err := source.download(t.Context(), release, &out, func(received, total int64) {
		if received <= last || total != int64(len(content)) {
			t.Errorf("progress %d/%d after %d", received, total, last)
		}
		last = received
	})
	if err != nil || size != int64(len(content)) || last != size || !bytes.Equal(out.Bytes(), content) {
		t.Fatal(size, last, err)
	}
	hang = true
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := source.download(ctx, release, io.Discard, func(int64, int64) { cancel() }); err == nil || err.Error() != "已取消更新" {
		t.Fatal(err)
	}
}
