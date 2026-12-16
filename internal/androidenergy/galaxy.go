package androidenergy

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/iosenergy"
)

// Samsung's standard nodes can repeat a cached reading for many seconds.
// Prefer the fuel gauge's µA/µV pair. Older firmware may only expose mA/µV.
const galaxyProbe = `cd /sys/class/power_supply/battery || exit 1
if [ -r batt_current_ua_now ] && [ -r batt_voltage_now ]; then
  echo uA
  cat batt_current_ua_now batt_voltage_now || exit 1
else
  echo mA
  cat current_now voltage_now || exit 1
fi
dumpsys battery`

func galaxyReading(output string) ([5]*float64, error) {
	var values [5]*float64
	unit, output, ok := strings.Cut(output, "\n")
	if !ok {
		return values, errors.New("缺少三星电流单位")
	}
	lines := strings.SplitN(output, "\n", 3)
	if len(lines) != 3 {
		return values, errors.New("三星电池读数不完整")
	}
	if err := discharging(lines[2]); err != nil {
		return values, err
	}
	current, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil {
		return values, errors.New("三星电池电流单位异常")
	}
	ma := math.Abs(float64(current))
	switch strings.TrimSpace(unit) {
	case "uA":
		ma /= 1000
	case "mA":
	default:
		return values, errors.New("无法识别三星电流单位")
	}
	if ma > 20000 {
		return values, errors.New("三星电池电流超出范围")
	}
	voltage, err := strconv.Atoi(strings.TrimSpace(lines[1]))
	if err != nil || voltage < 2000000 || voltage > 5000000 {
		return values, errors.New("三星电池电压单位异常")
	}
	volts := float64(voltage) / 1e6
	watts := ma * volts / 1000
	values[0], values[1], values[2] = &watts, &ma, &volts
	return values, nil
}

func streamGalaxy(ctx context.Context, serial string, receive func(iosenergy.Sample, string)) error {
	start := time.Now()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		probe, cancel := context.WithTimeout(ctx, 4*time.Second)
		before := time.Now()
		output, err := adbforward.DefaultRun(probe, "-s", serial, "shell", galaxyProbe)
		sampled := before.Add(time.Since(before) / 2)
		cancel()
		if err != nil {
			return err
		}
		values, err := galaxyReading(output)
		if err != nil {
			return err
		}
		receive(iosenergy.Sample{
			Source: "android-battery", Device: serial, Name: "整机电池",
			TimeNS: sampled.UnixNano(), Seconds: sampled.Sub(start).Seconds(), Values: values,
		}, "")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
