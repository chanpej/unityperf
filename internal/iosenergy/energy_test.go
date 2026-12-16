package iosenergy

import "testing"

func TestWindowPeakCoverageAndMissing(t *testing.T) {
	zero, peak := 0., 0.08137
	track := Track{Offsets: map[int]int64{2: 100}, Samples: []Sample{{TimeNS: 100, Values: [5]*float64{&zero}}, {TimeNS: 50000100, Values: [5]*float64{&peak}}, {TimeNS: 80000100, Values: [5]*float64{&zero}}, {Segment: 1, TimeNS: 90000100, Values: [5]*float64{&zero}}}}
	b := track.Window(2, 0, 100000000)
	if b.Values[0] == nil || *b.Values[0] != peak || b.CoveredMs != 80 || b.Values[1] != nil {
		t.Fatalf("%+v", b)
	}
	if track.Window(1, 0, 100000000).Values[0] != nil || track.Window(2, 100000000, 200000000).Values[0] != nil {
		t.Fatal("filled missing interval")
	}
	b = track.Window(2, 0, 50000000)
	if b.Values[0] == nil || *b.Values[0] != 0 {
		t.Fatal("lost observed zero")
	}
}
