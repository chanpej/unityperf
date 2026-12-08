package services

type MemoryCaptureProgress struct {
	Phase         string `json:"phase"`
	ReceivedBytes int    `json:"receivedBytes"`
}

func (p *PerfService) setMemoryPhase(phase string, size int) {
	p.mu.Lock()
	p.memoryProgress = MemoryCaptureProgress{Phase: phase, ReceivedBytes: size}
	p.mu.Unlock()
}

func (p *PerfService) GetMemoryCaptureProgress() MemoryCaptureProgress {
	p.mu.Lock()
	progress := p.memoryProgress
	p.mu.Unlock()
	if progress.Phase == "waiting" {
		started, size := p.client.MemoryCaptureProgress()
		if started {
			progress.Phase = "receiving"
			progress.ReceivedBytes = size
		}
	}
	return progress
}
