package androidenergy

import (
	"math"
	"strings"
	"testing"
)

func TestGalaxyBatteryUnitsAndCharging(t *testing.T) {
	const reading = "mA\r\n-492\r\n4280000\r\nAC powered: false\nUSB powered: false\nWireless powered: false\nstatus: 3"
	values, err := galaxyReading(reading)
	if err != nil || math.Abs(*values[0]-2.10576) > 1e-8 || *values[1] != 492 || *values[2] != 4.28 {
		t.Fatalf("incorrect SM-G9650 units: %v %v", values, err)
	}
	direct := strings.Replace(reading, "mA\r\n-492", "uA\r\n-651875", 1)
	values, err = galaxyReading(direct)
	if err != nil || math.Abs(*values[0]-0.651875*4.28) > 1e-8 || *values[1] != 651.875 {
		t.Fatalf("incorrect direct reading: %v %v", values, err)
	}
	for _, bad := range []string{strings.Replace(reading, "-492", "-492000", 1), strings.Replace(reading, "USB powered: false", "USB powered: true", 1)} {
		if _, err := galaxyReading(bad); err == nil {
			t.Fatal("unexpected reading accepted")
		}
	}
}

func TestBatteryGuard(t *testing.T) {
	const ok = "AC powered: false\n USB powered: false\n Wireless powered: false\n status: 3\n"
	if err := discharging(ok); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"AC powered: true", "USB powered: true", "Wireless powered: true", "Dock powered: true", "status: 2", "status: 5", "(UPDATES STOPPED -- use 'reset' to restart)"} {
		if discharging(ok+line) == nil {
			t.Errorf("accepted %s", line)
		}
	}
	if discharging(strings.ReplaceAll(ok, "USB powered: false", "")) == nil {
		t.Fatal("missing USB state accepted")
	}
}
func TestWirelessSerial(t *testing.T) {
	for serial, want := range map[string]bool{"0123456789abcdef": false, "emulator-5554": false, "127.0.0.1:5555": false, "192.0.2.72:5555": true, "adb-phone-XYZ._adb-tls-connect._tcp": true, "192.168.0.2:0": false} {
		if Wireless(serial) != want {
			t.Error(serial)
		}
	}
}
