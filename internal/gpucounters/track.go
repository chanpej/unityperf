// Package gpucounters samples GPU hardware counters on a phone over ADB. The
// programs that run there are in packages sdpcli (Adreno) and gpuprobe (Mali
// and PowerVR); both take the same commands and write the same CSV.
package gpucounters

import (
	"errors"
	"math"
	"slices"
	"sort"
	"time"
)

const (
	MaxSamples = 250000
	maxMetrics = 64
	Period     = 200 * time.Millisecond
	// A sample never speaks for more than this much time before it.
	maxHold = int64(5 * Period)
)

// Sample holds one row. Values follow Track.Metrics; missing or nil entries
// were not collected. The counters cover the time up to TimeNS (host clock).
type Sample struct {
	TimeNS  int64      `json:"t"`
	Segment int        `json:"s"`
	Values  []*float64 `json:"v"`
}

// Track is the counter recording of one capture. Offsets map each Player clock
// epoch to the host clock.
type Track struct {
	Device  string        `json:"device"`
	GPU     string        `json:"gpu,omitempty"` // Empty in recordings made by v0.2.12 and earlier.
	Metrics []string      `json:"metrics"`
	Samples []Sample      `json:"samples"`
	Offsets map[int]int64 `json:"offsets,omitempty"`
}

// Append adds a row whose values belong to names, which may differ from the
// metrics recorded so far. It reports false when the row cannot be kept.
func (t *Track) Append(timeNS int64, segment int, names []string, values []float64) bool {
	if n := len(t.Samples); n >= MaxSamples || (n > 0 && timeNS <= t.Samples[n-1].TimeNS) {
		return false
	}
	row := make([]*float64, len(t.Metrics), len(t.Metrics)+len(names))
	for i, name := range names {
		at := slices.Index(t.Metrics, name)
		if at < 0 {
			if len(t.Metrics) == maxMetrics {
				continue
			}
			at = len(t.Metrics)
			t.Metrics = append(t.Metrics, name)
			row = append(row, nil)
		}
		row[at] = &values[i]
	}
	t.Samples = append(t.Samples, Sample{TimeNS: timeNS, Segment: segment, Values: row})
	return true
}

func (t *Track) Validate() error {
	if len(t.Samples) == 0 || len(t.Samples) > MaxSamples || len(t.Metrics) == 0 || len(t.Metrics) > maxMetrics {
		return errors.New("invalid GPU counter track")
	}
	for i, s := range t.Samples {
		if len(s.Values) > len(t.Metrics) || (i > 0 && s.TimeNS <= t.Samples[i-1].TimeNS) {
			return errors.New("invalid GPU counter sample")
		}
		for _, v := range s.Values {
			if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
				return errors.New("invalid GPU counter value")
			}
		}
	}
	return nil
}

// since returns when the period measured by sample i began.
func (t *Track) since(i int) int64 {
	s := t.Samples[i]
	if i > 0 && t.Samples[i-1].Segment == s.Segment {
		return max(t.Samples[i-1].TimeNS, s.TimeNS-maxHold)
	}
	start := s.TimeNS - int64(Period)
	if i > 0 {
		start = max(start, t.Samples[i-1].TimeNS)
	}
	return start
}

// Mean averages a metric over a host clock range, weighted by overlap. It is
// nil when nothing was measured there.
func (t *Track) Mean(metric int, start, end int64) *float64 {
	if end <= start || metric < 0 {
		return nil
	}
	var sum, weight float64
	i := sort.Search(len(t.Samples), func(i int) bool { return t.Samples[i].TimeNS > start })
	for ; i < len(t.Samples); i++ {
		from := t.since(i)
		if from >= end {
			break
		}
		s := t.Samples[i]
		if metric >= len(s.Values) || s.Values[metric] == nil {
			continue
		}
		w := float64(min(end, s.TimeNS) - max(start, from))
		sum += *s.Values[metric] * w
		weight += w
	}
	if weight <= 0 {
		return nil
	}
	mean := sum / weight
	return &mean
}
