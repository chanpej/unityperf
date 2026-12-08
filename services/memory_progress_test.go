package services

import "testing"

func TestMemoryProgressClearsAfterFailure(t *testing.T) {
	p := NewPerfService()
	defer p.ServiceShutdown()
	if _, err := p.CaptureMiniGameMemory(); err == nil {
		t.Fatal("disconnected capture succeeded")
	}
	if got := p.GetMemoryCaptureProgress(); got.Phase != "" || got.ReceivedBytes != 0 {
		t.Fatalf("stale progress: %+v", got)
	}
	if !p.memoryCaptureMu.TryLock() {
		t.Fatal("capture lock was not released")
	}
	defer p.memoryCaptureMu.Unlock()
	p.setMemoryPhase("converting", 1234)
	if _, err := p.CaptureMiniGameMemory(); err == nil {
		t.Fatal("concurrent capture accepted")
	}
	if got := p.GetMemoryCaptureProgress(); got.Phase != "converting" || got.ReceivedBytes != 1234 {
		t.Fatalf("concurrent request changed progress: %+v", got)
	}
}
