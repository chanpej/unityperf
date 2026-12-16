package androidenergy

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"unityperf/internal/adbforward"
)

func Wireless(serial string) bool {
	endpoint, err := netip.ParseAddrPort(serial)
	if err == nil {
		return endpoint.Port() != 0 && endpoint.Addr().IsGlobalUnicast()
	}
	// Android's paired wireless debugging can use an mDNS service name.
	return strings.HasPrefix(serial, "adb-") && strings.HasSuffix(strings.TrimSuffix(serial, "."), "._adb-tls-connect._tcp")
}

func checkPower(ctx context.Context, serial string, run adbforward.Runner) error {
	if !Wireless(serial) {
		return errors.New("安卓功耗需要无线 ADB，请连接手机 Wi-Fi 地址后拔掉 USB 线")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := run(ctx, "-s", serial, "shell", "dumpsys", "battery")
	if err != nil {
		return fmt.Errorf("无法确认电池状态：%w", err)
	}
	return discharging(out)
}

func discharging(out string) error {
	unknown := errors.New("无法确认手机由电池供电，暂停功耗采集")
	if strings.Contains(out, "UPDATES STOPPED") {
		return unknown
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if strings.HasSuffix(key, " powered") {
			if value == "true" {
				return errors.New("检测到外部供电，请拔线并移开无线充电器，放电后自动采集")
			}
			if value != "false" {
				return unknown
			}
			seen[key] = true
		}
		if key == "status" {
			seen[key] = value == "3" // BatteryManager.BATTERY_STATUS_DISCHARGING
		}
	}
	if !seen["AC powered"] || !seen["USB powered"] || !seen["Wireless powered"] || !seen["status"] {
		return unknown
	}
	return nil
}
