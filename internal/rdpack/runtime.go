// Package rdpack provides UnityPerf's versioned, offline RenderDoc runtime.
package rdpack

import (
	"archive/zip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const Version = "1.34"
const prefix = "gpu/"
const bundle = "assets/runtime.zip"
const Worker = "UnityPerfGPU.exe"

var prepareMu sync.Mutex

func Available() bool {
	_, err := fs.Stat(assets, bundle)
	return err == nil
}

// Executable extracts only on actual use. Reading the archive via ReaderAt
// avoids a second copy of the ZIP on the heap.
func Executable() (string, error) {
	prepareMu.Lock()
	defer prepareMu.Unlock()
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	file, err := assets.Open(bundle)
	if err != nil {
		return "", errors.New("缺少内置 RenderDoc 资源，请使用 Windows 完整构建")
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return "", err
	}
	z, err := zip.NewReader(file.(io.ReaderAt), stat.Size())
	if err != nil {
		return "", err
	}
	manifest, err := assets.ReadFile("assets/hashes.json")
	if err != nil {
		return "", err
	}
	hashes := map[string]string{}
	if err = json.Unmarshal(manifest, &hashes); err != nil {
		return "", err
	}
	sum := sha256.Sum256(manifest)
	dir := filepath.Join(base, "UnityPerf", "Runtime", fmt.Sprintf("RenderDoc-%s-%x", Version, sum[:6]))
	return prepare(dir, z, hashes)
}

func prepare(dir string, z *zip.Reader, hashes map[string]string) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	files := 0
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel, ok := strings.CutPrefix(f.Name, prefix)
		name, err := filepath.Localize(rel)
		want := hashes[f.Name]
		if !ok || err != nil || !f.Mode().IsRegular() || len(want) != 64 {
			return "", fmt.Errorf("RenderDoc 资源清单异常：%s", f.Name)
		}
		if !matches(root, name, want) {
			if err := restore(root, name, f, want); err != nil {
				return "", fmt.Errorf("准备内置 RenderDoc 文件 %s 失败：%w", name, err)
			}
		}
		files++
	}
	if files != len(hashes) || hashes[prefix+Worker] == "" {
		return "", errors.New("RenderDoc 资源不完整")
	}
	return filepath.Join(dir, Worker), nil
}

func matches(root *os.Root, name, want string) bool {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := root.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	h := sha256.New()
	_, err = io.Copy(h, file)
	return err == nil && hex.EncodeToString(h.Sum(nil)) == want
}

// Publish each file only after its complete bytes have been verified. Another
// UnityPerf instance may have finished the same file while this one was busy.
func restore(root *os.Root, name string, f *zip.File, want string) error {
	if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	temp := ".extract-" + rand.Text()
	out, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), src)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("SHA-256 校验失败")
	}
	if err = root.Rename(temp, name); err != nil && !matches(root, name, want) {
		return err
	}
	return nil
}
