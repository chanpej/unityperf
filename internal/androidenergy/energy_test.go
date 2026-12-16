package androidenergy

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"testing"
	"time"
	"unityperf/internal/iosenergy"
)

func field(k uint64, v uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(nil, k<<3), v)
}
func blob(k uint64, b []byte) []byte {
	return append(binary.AppendUvarint(binary.AppendUvarint(nil, k<<3|2), uint64(len(b))), b...)
}
func TestCountersAndBounds(t *testing.T) {
	current := int64(-142000)
	battery := append(field(3, uint64(current)), field(7, 3903000)...)
	packet := append(field(8, 1000000000), blob(38, battery)...)
	calls := 0
	if err := ReadTrace(bytes.NewReader(blob(1, packet)), func(stamp int64, i, v float64) {
		calls++
		if stamp != 1000000000 || i != -142000 || v != 3903000 {
			t.Fatal(stamp, i, v)
		}
	}); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	for _, data := range [][]byte{{10, 255}, {10, 2, 64}, blob(1, []byte{255}), binary.AppendUvarint([]byte{10}, 5<<20)} {
		if ReadTrace(bytes.NewReader(data), func(int64, float64, float64) { t.Fatal("accepted malformed data") }) == nil {
			t.Fatal("missing bounds error")
		}
	}
}
func TestMissingVoltageDoesNotInventPower(t *testing.T) {
	packet := append(field(8, 100), blob(38, field(3, 100000))...)
	if err := ReadTrace(bytes.NewReader(blob(1, packet)), func(int64, float64, float64) { t.Fatal("missing voltage accepted") }); err != nil {
		t.Fatal(err)
	}
}
func TestLiveAndroidPower(t *testing.T) {
	serial := os.Getenv("UNITYPERF_TEST_ANDROID_POWER")
	if serial == "" {
		t.Skip("requires Android device")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	count := 0
	var last int64
	err := Stream(ctx, serial, func(s iosenergy.Sample, status string) {
		if s.Values[0] == nil || s.Values[1] == nil || s.Values[2] == nil {
			t.Fatal("missing power values")
		}
		if s.TimeNS <= last {
			t.Fatal("clock order")
		}
		last = s.TimeNS
		count++
		t.Logf("%.4f W %.1f mA %.3f V", *s.Values[0], *s.Values[1], *s.Values[2])
		if count == 4 {
			cancel()
		}
	})
	if count < 4 {
		t.Fatalf("samples=%d, error=%v", count, err)
	}
}
