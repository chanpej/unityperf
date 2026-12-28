package unityprofiler

import (
	"errors"
	"strings"
	"testing"

	"unityperf/internal/profileframe"
)

func TestStreamReplayErrors(t *testing.T) {
	example := ExampleRecording()
	unsupported := EncodeStreamHeader(StreamHeader{FormatVersion: 1}, 2019, 4, 1, 0, 1)
	for name, test := range map[string]struct {
		chunks [][]byte
		want   string
	}{
		"empty":       {nil, "为空"},
		"no header":   {example[1:], ErrNoStreamHeader.Error()},
		"unsupported": {[][]byte{unsupported}, "不受支持"},
		"no frames":   {example[:2], "未能从原始数据中解析出任何帧"},
	} {
		replay := NewStreamReplay(func(profileframe.Frame) {})
		for _, chunk := range test.chunks {
			if !replay.Feed(chunk) {
				break
			}
		}
		if err := replay.Finish(); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v, want %q", name, err, test.want)
		}
	}
	if err := VisitFrames(example[1:], nil, func(profileframe.Frame) {}); !errors.Is(err, ErrNoStreamHeader) {
		t.Errorf("VisitFrames without header: %v", err)
	}
}
