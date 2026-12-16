// Rebuild the compact runtime after compiling native/main.cpp. Only exact
// allowlisted files from the verified upstream release enter the archive.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const releaseHash = "6d4cbcca8a9fb93aa6994a4561a4384f6572dc78dadae1c775a780d806c0781e"
const assets = "internal/rdpack/assets"

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: go run ./build/renderdoc <official-1.34-win64.zip> <UnityPerfGPU.exe>")
	}
	if err := pack(os.Args[1], os.Args[2]); err != nil {
		log.Fatal(err)
	}
}
func pack(release, worker string) error {
	f, err := os.Open(release)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	if err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != releaseHash {
		return fmt.Errorf("unexpected RenderDoc SHA-256")
	}
	archive, err := zip.NewReader(f, size)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(assets, "runtime-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	dst := zip.NewWriter(tmp)
	hashes := map[string]string{}
	for _, name := range []string{
		"UnityPerfGPU.exe", "renderdoc.dll", "renderdoccmd.exe", "LICENSE.md", "JSON-LICENSE.txt",
		"plugins/android/org.renderdoc.renderdoccmd.arm32.apk",
		"plugins/android/org.renderdoc.renderdoccmd.arm64.apk",
	} {
		var in io.ReadCloser
		switch name {
		case "UnityPerfGPU.exe":
			in, err = os.Open(worker)
		case "JSON-LICENSE.txt":
			in, err = os.Open(filepath.Join(assets, name))
		default:
			in, err = archive.Open("RenderDoc_1.34_64/" + name)
		}
		if err != nil {
			return err
		}
		key := "gpu/" + name
		method := uint16(zip.Deflate)
		if strings.HasSuffix(name, ".apk") {
			method = zip.Store
		}
		out, err := dst.CreateHeader(&zip.FileHeader{Name: key, Method: method})
		if err == nil {
			hash.Reset()
			_, err = io.Copy(io.MultiWriter(out, hash), in)
		}
		in.Close()
		if err != nil {
			return err
		}
		hashes[key] = hex.EncodeToString(hash.Sum(nil))
	}
	if err = dst.Close(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	manifest, err := json.MarshalIndent(hashes, "", "  ")
	if err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(assets, "runtime.zip")); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(assets, "hashes.json"), append(manifest, '\n'), 0644)
}
