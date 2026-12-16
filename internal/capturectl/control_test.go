package capturectl

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"unityperf/services"
)

type testSession struct{ state services.Status }

func (s *testSession) Status() services.Status { return s.state }
func (s *testSession) Clear()                  { s.state.TotalFrames = 0 }
func (s *testSession) SetRecording(on bool)    { s.state.Recording = on }
func (s *testSession) ExportCapture(path string) error {
	return os.WriteFile(path, []byte("test capture"), 0600)
}
func TestSocketLifecycle(t *testing.T) {
	s := &testSession{state: services.Status{TotalFrames: 8}}
	dir := t.TempDir()
	l, err := Listen(s, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	request := func(cmd string) Reply {
		c, err := net.Dial("unix", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if err = json.NewEncoder(c).Encode(cmd); err != nil {
			t.Fatal(err)
		}
		var r Reply
		if err = json.NewDecoder(c).Decode(&r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := request("scene"); r.Error == "" || r.Status.TotalFrames != 8 {
		t.Fatal(r)
	}
	s.state.Connected = true
	if r := request("arm"); !r.Status.Recording || r.Status.TotalFrames != 8 {
		t.Fatal(r)
	}
	if r := request("scene"); r.Error != "" || r.Status.TotalFrames != 0 || !r.Status.Recording {
		t.Fatal(r)
	}
	r := request("finish")
	if r.Error != "" || r.Status.Recording || filepath.Dir(r.Path) != dir {
		t.Fatal(r)
	}
	if _, err = os.Stat(r.Path); err != nil {
		t.Fatal(err)
	}
}
