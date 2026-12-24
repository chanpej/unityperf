package screenshots

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// fakeRecording sends a shot every streamInterval, like screenrecord does,
// after a start-up delay and until its own time limit.
func fakeRecording(delay, limit time.Duration) func(context.Context, func(Shot) bool) {
	return func(ctx context.Context, consume func(Shot) bool) {
		end := time.Now().Add(limit)
		wait := delay
		for time.Now().Add(wait).Before(end) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if !consume(Shot{TimeNS: time.Now().UnixNano()}) {
				return
			}
			wait = streamInterval
		}
	}
}

func dead(context.Context, func(Shot) bool) {}

func collect(t *testing.T, r *Recorder, length time.Duration) (track Track, modes map[string]int, ok bool, took time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), length)
	defer cancel()
	modes = map[string]int{}
	start := time.Now()
	ok = r.Stream(ctx, func(shot Shot) bool {
		modes[r.Mode()]++
		track.Append(shot)
		return true
	})
	return track, modes, ok, time.Since(start)
}

func largestGap(shots []Shot) (gap time.Duration) {
	for i := 1; i < len(shots); i++ {
		gap = max(gap, time.Duration(shots[i].TimeNS-shots[i-1].TimeNS))
	}
	return gap
}

func TestRecorderCoversHalfAnHourWithoutGaps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NewRecorder("")
		r.h264, r.rgb = fakeRecording(800*time.Millisecond, recordLimit), dead
		track, modes, ok, _ := collect(t, r, 30*time.Minute)
		if !ok || modes[ModeH264] == 0 || len(modes) != 1 {
			t.Fatal(ok, modes)
		}
		if gap := largestGap(track.Shots); gap > 2*streamInterval {
			t.Fatalf("gap of %v while switching recordings", gap)
		}
		if first := track.Shots[0].TimeNS - time.Now().Add(-30*time.Minute).UnixNano(); first > int64(time.Second) || len(track.Shots) < 14000 {
			t.Fatalf("%d shots, first after %v", len(track.Shots), time.Duration(first))
		}
	})
}

func TestRecorderKeepsRecordingWhenSuccessorFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, starts := NewRecorder(""), 0
		r.rgb = dead
		r.h264 = func(ctx context.Context, consume func(Shot) bool) {
			if starts++; starts != 2 {
				fakeRecording(500*time.Millisecond, recordLimit)(ctx, consume)
			}
		}
		track, _, ok, _ := collect(t, r, 10*time.Minute)
		if gap := largestGap(track.Shots); !ok || gap > time.Second {
			t.Fatal(ok, gap)
		}
	})
}

func TestRecorderFallsBackAndReturnsToH264(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, start := NewRecorder(""), time.Now()
		r.rgb = fakeRecording(500*time.Millisecond, recordLimit)
		r.h264 = func(ctx context.Context, consume func(Shot) bool) {
			if time.Since(start) > time.Minute {
				fakeRecording(500*time.Millisecond, recordLimit)(ctx, consume)
			}
		}
		_, modes, ok, _ := collect(t, r, 10*time.Minute)
		if !ok || modes[ModeRGB] == 0 || modes[ModeH264] < modes[ModeRGB] {
			t.Fatal(ok, modes)
		}
	})
}

func TestRecorderReportsUnusablePhone(t *testing.T) {
	for name, record := range map[string]func(context.Context, func(Shot) bool){
		"no output": dead,
		"crashes":   fakeRecording(100*time.Millisecond, time.Second),
	} {
		synctest.Test(t, func(t *testing.T) {
			r := NewRecorder("")
			r.h264, r.rgb = record, record
			if _, _, ok, took := collect(t, r, 10*time.Minute); ok || took > 30*time.Second {
				t.Fatalf("%s: ok=%v after %v", name, ok, took)
			}
		})
	}
}

func TestRecorderStopsWithConsumer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, count := NewRecorder(""), 0
		r.h264, r.rgb = fakeRecording(0, recordLimit), dead
		if !r.Stream(t.Context(), func(Shot) bool { count++; return count < 5 }) || count != 5 {
			t.Fatal(count)
		}
	})
}

func TestRateLimiterKeepsAverage(t *testing.T) {
	for _, refresh := range []int{30, 60, 90, 120} {
		var limiter rateLimiter
		count, start := 0, time.Unix(1000, 0)
		for i := range refresh * 10 {
			if limiter.allow(start.Add(time.Duration(i) * time.Second / time.Duration(refresh))) {
				count++
			}
		}
		if count < 79 || count > 81 {
			t.Errorf("%d Hz gave %d pictures in 10 s", refresh, count)
		}
	}
}

func TestLongTrackThinsEvenly(t *testing.T) {
	var track Track
	const hours = 2
	total := hours * 3600 * 8
	for i := range total {
		snapshot := track.Shots
		before := len(snapshot)
		track.Append(Shot{Epoch: 1, TimeNS: int64(i) * int64(streamInterval), Streamed: true, JPEG: []byte{1}})
		if i == MaxShots && (before != MaxShots || snapshot[1].TimeNS != int64(streamInterval)) {
			t.Fatal("thinning changed a snapshot taken earlier")
		}
	}
	if len(track.Shots) > MaxShots || track.Shots[0].TimeNS != 0 || track.Shots[len(track.Shots)-1].TimeNS != int64(total-1)*int64(streamInterval) {
		t.Fatalf("%d shots", len(track.Shots))
	}
	if gap := largestGap(track.Shots); gap > 8*streamInterval {
		t.Fatalf("gap of %v", gap)
	}
	bytes := 0
	for _, shot := range track.Shots {
		bytes += len(shot.JPEG)
	}
	if bytes != track.bytes {
		t.Fatal("size accounting is wrong")
	}
	// Every shot in its own epoch: nothing lies between two neighbours.
	track = Track{}
	for i := range MaxShots + 5 {
		track.Append(Shot{Epoch: i, TimeNS: int64(i)})
	}
	if len(track.Shots) != MaxShots {
		t.Fatal(len(track.Shots))
	}
}
