package services

import (
	"errors"
	"fmt"
	"os"

	"unityperf/internal/memsnap"
	"unityperf/internal/upac"
)

// Read the selected session entry on demand. Library polling never parses heaps.
func (p *PerfService) MemorySnapshotDetails(id string) (memsnap.Details, error) {
	p.mu.Lock()
	var entry *upac.MemoryEntry
	for i := range p.memoryEntries {
		if id == fmt.Sprintf("%s-%d-%d", p.historyInstance, p.captureGeneration, i) {
			copy := p.memoryEntries[i]
			entry = &copy
			break
		}
	}
	p.mu.Unlock()
	if entry == nil {
		return memsnap.Details{}, errors.New("快照已不在当前会话，请重新选择")
	}
	if entry.Source != "snap" {
		return memsnap.Details{}, errors.New("Android PSS 不包含对象或托管堆快照")
	}
	if entry.CachePath != "" {
		return memsnap.Inspect(entry.CachePath)
	}
	data, err := entry.Snapshot()
	if err != nil {
		return memsnap.Details{}, fmt.Errorf("无法读取内存快照：%w", err)
	}
	if len(data) == 0 {
		return memsnap.Details{}, errors.New("快照只有类型摘要，缺少完整 .snap 数据")
	}
	f, err := os.CreateTemp("", "unityperf-inspect-*.snap")
	if err != nil {
		return memsnap.Details{}, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return memsnap.Details{}, err
	}
	if err = f.Close(); err != nil {
		return memsnap.Details{}, err
	}
	return memsnap.Inspect(f.Name())
}
