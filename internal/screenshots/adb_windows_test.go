package screenshots

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as adb so that the real process and pipe handling
// are covered without a phone.
func TestMain(m *testing.M) {
	if file := os.Getenv("FAKE_ADB_STREAM"); file != "" {
		fakeADB(file, strings.Join(os.Args[1:], " "))
		return
	}
	os.Exit(m.Run())
}

func fakeADB(file, command string) {
	switch {
	case strings.Contains(command, "dumpsys"):
		os.Stdout.WriteString("init=1080x2400 cur=2400x1080 app=2400x1080")
	case strings.Contains(command, "--output-format=h264") && strings.Contains(command, "--size 640x288"):
		stream, _ := os.Open(file)
		for {
			var size uint32
			if binary.Read(stream, binary.LittleEndian, &size) != nil {
				time.Sleep(time.Minute) // A still screen: connected but silent.
				return
			}
			if _, err := io.CopyN(os.Stdout, stream, int64(size)); err != nil {
				return
			}
			time.Sleep(16 * time.Millisecond)
		}
	}
}

func TestStreamDecodesScreenrecordOutput(t *testing.T) {
	units := encodeTestStream(t, 640, 288, 120)
	var packed bytes.Buffer
	for _, unit := range units {
		binary.Write(&packed, binary.LittleEndian, uint32(len(unit)))
		packed.Write(unit)
	}
	dir := t.TempDir()
	stream := filepath.Join(dir, "stream")
	self, err := os.ReadFile(os.Args[0])
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "adb.exe"), self, 0700)
	}
	if err == nil {
		err = os.WriteFile(stream, packed.Bytes(), 0600)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_ADB_STREAM", stream)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	recorder := NewRecorder("phone")
	var shots []Shot
	if !recorder.Stream(ctx, func(shot Shot) bool { shots = append(shots, shot); return true }) || recorder.Mode() != ModeH264 {
		t.Fatal("stream failed, mode", recorder.Mode())
	}
	if len(shots) < 10 {
		t.Fatalf("%d shots", len(shots))
	}
	size := 0
	for _, shot := range shots {
		config, err := jpeg.DecodeConfig(bytes.NewReader(shot.JPEG))
		if err != nil || config.Width != 640 || config.Height != 288 || !shot.Streamed {
			t.Fatal(config, err)
		}
		size += len(shot.JPEG)
	}
	t.Logf("%d shots, %d bytes each", len(shots), size/len(shots))
}
