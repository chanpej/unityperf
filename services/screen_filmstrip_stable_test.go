package services

import (
	"testing"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
)

// 实时录制时帧窗口每次刷新都右移几帧，仍在窗口内的缩略图应保持同一张截图。
func TestScreenFilmstripKeepsThumbnailsWhileWindowSlides(t *testing.T) {
	p := NewPerfService()
	defer p.ServiceShutdown()
	const frameNS = int64(16_000_000)
	for i := range 400 {
		frame := profileframe.New(protocol.FrameData{FrameIndex: uint64(100 + i)}, nil)
		frame.ClockEpoch = 1
		frame.PlayerStartNS = int64(i) * frameNS
		frame.PlayerEndNS = int64(i+1) * frameNS
		p.session.AppendFrame(frame)
	}
	p.screen.track.Offsets = map[int]int64{1: 0}
	for i := 0; i < 400; i += 3 {
		p.screen.track.Shots = append(p.screen.track.Shots, screenshots.Shot{Epoch: 1, TimeNS: int64(i+1) * frameNS, JPEG: []byte("shot")})
	}
	inside := func(strip ScreenFilmstrip, from, to int) []string {
		var ids []string
		for _, thumb := range strip.Thumbnails {
			if thumb.Frame >= from && thumb.Frame < to {
				ids = append(ids, thumb.ID)
			}
		}
		return ids
	}
	const window = 300
	first := p.ScreenFilmstrip(0, window, -1)
	if len(first.Thumbnails) < 8 || len(first.Thumbnails) > 11 {
		t.Fatalf("got %d thumbnails", len(first.Thumbnails))
	}
	for _, shift := range []int{1, 2, 5, 9, 17} {
		next := p.ScreenFilmstrip(shift, window, -1)
		if len(next.Thumbnails) > 11 {
			t.Fatalf("shift %d: got %d thumbnails", shift, len(next.Thumbnails))
		}
		// 格宽 32 帧：[32, 288) 的格子在两个窗口内都完整可见。
		want, got := inside(first, 32, 288), inside(next, 32, 288)
		if len(want) == 0 || len(want) != len(got) {
			t.Fatalf("shift %d: %v vs %v", shift, want, got)
		}
		for i := range want {
			if want[i] != got[i] {
				t.Fatalf("shift %d: thumbnail %d changed from %s to %s", shift, i, want[i], got[i])
			}
		}
	}
}

func TestStableThumbnailsKeepsSparseShots(t *testing.T) {
	var candidates []filmstripCandidate
	for _, frame := range []int{3, 70, 140, 290} {
		candidates = append(candidates, filmstripCandidate{thumbnail: ScreenThumbnail{Frame: frame}})
	}
	if got := stableThumbnails(candidates, 300, 10); len(got) != 4 {
		t.Fatalf("sparse shots dropped: %d", len(got))
	}
	if got := stableThumbnails(candidates[:1], 0, 10); len(got) != 1 {
		t.Fatalf("empty window: %d", len(got))
	}
}
