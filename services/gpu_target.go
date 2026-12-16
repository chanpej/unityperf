package services

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"unityperf/internal/adbforward"
)

type GPUTarget struct {
	Serial     string `json:"serial"`
	PackageID  string `json:"packageId"`
	Activity   string `json:"activity"`
	Debuggable bool   `json:"debuggable"`
	GPU        string `json:"gpu"`
	APILevel   int    `json:"apiLevel"`
	Running    bool   `json:"running"`
	Foreground bool   `json:"foreground"`
	ABI        string `json:"abi"`
}

var (
	gpuSerial   = regexp.MustCompile(`^[A-Za-z0-9_\[][A-Za-z0-9.:%_\[\]-]*$`)
	gpuActivity = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)+$`)
)

const gpuDeviceProbe = `echo sdk=$(getprop ro.build.version.sdk)
dumpsys SurfaceFlinger | grep 'GLES:'
dumpsys activity activities | grep -E 'topResumedActivity|mResumedActivity|mFocusedActivity|mCurrentFocus|Permission Denial|SecurityException' || true`

// InspectGPUTarget only queries the selected Android transport. It never starts
// or stops an app, enables layers, or changes the Unity connection.
func (p *PerfService) InspectGPUTarget(serial, packageID string) (GPUTarget, error) {
	if !gpuSerial.MatchString(serial) {
		return GPUTarget{}, errors.New("请选择已授权的 Android 设备")
	}
	// Only a canonical package name can be interpolated into an adb shell command.
	if packageID != "" && (packageID != adbforward.NormalizePackageID(packageID) || adbforward.ValidatePackageID(packageID) != nil) {
		return GPUTarget{}, errors.New("请输入完整的 Android 应用包名")
	}
	p.mu.Lock()
	run := p.adbRun
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	shell := func(command string) (string, error) {
		out, err := run(ctx, "-s", serial, "shell", command)
		if ctx.Err() != nil {
			return "", errors.New("读取抓帧目标超时，请检查 ADB 连接")
		}
		if strings.Contains(out, "Permission Denial") || strings.Contains(out, "SecurityException") || strings.Contains(out, "Permission denied") {
			return "", errors.New("没有读取抓帧目标的权限，请检查设备的 ADB 调试授权")
		}
		if err != nil {
			return "", fmt.Errorf("读取抓帧目标失败，请检查设备及调试授权：%w", err)
		}
		return strings.ReplaceAll(out, "\r", ""), nil
	}
	device, err := shell(gpuDeviceProbe)
	if err != nil {
		return GPUTarget{}, err
	}
	foreground := adbforward.ParseForegroundPackage(device)
	if packageID == "" {
		if adbforward.ValidatePackageID(foreground) != nil {
			return GPUTarget{}, errors.New("未识别到前台应用，请将游戏切到前台或填写包名")
		}
		packageID = foreground
	}
	target := GPUTarget{Serial: serial, PackageID: packageID, Foreground: foreground == packageID}
	for row := range strings.SplitSeq(device, "\n") {
		line := strings.TrimSpace(row)
		if sdk, ok := strings.CutPrefix(line, "sdk="); ok {
			target.APILevel, _ = strconv.Atoi(sdk)
		}
		if gles, ok := strings.CutPrefix(line, "GLES:"); ok {
			// SurfaceFlinger reports vendor, renderer and driver in that order.
			if fields := strings.SplitN(gles, ",", 3); len(fields) > 1 {
				target.GPU = strings.TrimSpace(fields[1])
			}
		}
	}
	if target.APILevel <= 0 {
		return GPUTarget{}, errors.New("无法读取 Android API 级别，请检查设备连接")
	}
	// Resolve the launcher, since the currently resumed activity may be private.
	// Use the numeric user id for pm on Android versions that ignore "current".
	app, err := shell(fmt.Sprintf(`pm list packages --user $(am get-current-user) %[1]s
dumpsys package %[1]s | grep -E '^[[:space:]]*(flags=|pkgFlags=|primaryCpuAbi=|Permission Denial|SecurityException)'
ps -A -o NAME | grep -F %[1]s
cmd package resolve-activity --brief --user current -a android.intent.action.MAIN -c android.intent.category.LAUNCHER %[1]s`, packageID))
	if err != nil {
		return GPUTarget{}, err
	}
	var installed, flags bool
	target.Running = target.Foreground
	for row := range strings.SplitSeq(app, "\n") {
		line := strings.TrimSpace(row)
		switch {
		case line == "package:"+packageID:
			installed = true
		case strings.HasPrefix(line, "flags=[") || strings.HasPrefix(line, "pkgFlags=["):
			flags = true
			names := strings.Trim(strings.SplitN(line, "=", 2)[1], "[] ")
			target.Debuggable = target.Debuggable || slices.Contains(strings.Fields(names), "DEBUGGABLE")
		case strings.HasPrefix(line, "primaryCpuAbi="):
			if abi := strings.TrimPrefix(line, "primaryCpuAbi="); abi != "null" {
				target.ABI = abi
			}
		case line == packageID || strings.HasPrefix(line, packageID+":"):
			target.Running = true
		case strings.HasPrefix(line, packageID+"/"):
			name := strings.TrimPrefix(line, packageID+"/")
			if strings.HasPrefix(name, ".") {
				name = packageID + name
			}
			if gpuActivity.MatchString(name) {
				target.Activity = name
			}
		}
	}
	if !installed {
		return GPUTarget{}, fmt.Errorf("当前 Android 用户未安装 %s", packageID)
	}
	if !flags {
		return GPUTarget{}, fmt.Errorf("无法读取 %s 的调试标志，请检查设备权限", packageID)
	}
	return target, nil
}
