package services

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"unityperf/internal/adbforward"
)

const gpuDeviceOutput = "* daemon started successfully\r\nsdk=29\r\nGLES: Qualcomm, Adreno (TM) 630, OpenGL ES 3.2\r\n    mResumedActivity: ActivityRecord{630e616 u0 com.example.game/.PrivateActivity t847}"

func TestInspectGPUTargetSelectedTransport(t *testing.T) {
	const serial = "10.0.0.8:5555"
	calls := 0
	p := &PerfService{adbRun: func(ctx context.Context, args ...string) (string, error) {
		if end, ok := ctx.Deadline(); !ok || time.Until(end) > 8*time.Second {
			t.Fatal("missing bounded deadline")
		}
		if len(args) != 4 || args[0] != "-s" || args[1] != serial || args[2] != "shell" {
			t.Fatal(args)
		}
		calls++
		if args[3] == gpuDeviceProbe {
			return gpuDeviceOutput, nil
		}
		if !strings.Contains(args[3], "dumpsys package com.example.game |") {
			t.Fatal(args)
		}
		return "package:com.example.game\r\n  primaryCpuAbi=arm64-v8a\r\n  flags=[ DEBUGGABLE HAS_CODE ]\r\ncom.example.game\r\ncom.example.game/.Launcher", nil
	}}
	got, err := p.InspectGPUTarget(serial, "")
	want := GPUTarget{Serial: serial, PackageID: "com.example.game", Activity: "com.example.game.Launcher", GPU: "Adreno (TM) 630", Debuggable: true, APILevel: 29, Running: true, Foreground: true, ABI: "arm64-v8a"}
	if got != want || err != nil || calls != 2 {
		t.Fatalf("got %+v, err %v, calls %d", got, err, calls)
	}
}

func TestInspectGPUTargetExplicitPackage(t *testing.T) {
	for _, process := range []string{"com.example.other:game", "com.example.other", "com.example.other2"} {
		p := &PerfService{adbRun: func(ctx context.Context, args ...string) (string, error) {
			if args[3] == gpuDeviceProbe {
				return gpuDeviceOutput, nil
			}
			if !strings.Contains(args[3], "dumpsys package com.example.other |") {
				t.Fatal(args)
			}
			return "package:com.example.other\n pkgFlags=[ NOT_DEBUGGABLE HAS_CODE ]\nprimaryCpuAbi=null\n" + process + "\ncom.example.other2/.Main", nil
		}}
		got, err := p.InspectGPUTarget("USB1", "com.example.other")
		if err != nil || got.Foreground || got.Running != (process != "com.example.other2") || got.Debuggable || got.Activity != "" || got.ABI != "" {
			t.Fatal(got, err)
		}
	}
}

func TestInspectGPUTargetRejectsInvalidInputBeforeADB(t *testing.T) {
	p := &PerfService{adbRun: func(_ context.Context, args ...string) (string, error) {
		t.Fatal("unexpected command", args)
		return "", nil
	}}
	for _, serial := range []string{"", "-d", "abc;echo", "usb\n"} {
		if _, err := p.InspectGPUTarget(serial, ""); err == nil {
			t.Fatal(serial)
		}
	}
	for _, pkg := range []string{"com.game/Bad", "com.game;echo", "com.game$(id)", "com.game\n", "  ", "Unity-com.game"} {
		if _, err := p.InspectGPUTarget("USB1", pkg); err == nil {
			t.Fatal(pkg)
		}
	}
}

func TestInspectGPUTargetErrors(t *testing.T) {
	for _, tc := range []struct {
		device, app string
		err         error
		want        string
	}{
		{"sdk=29\nmResumedActivity: null", "", nil, "前台应用"},
		{gpuDeviceOutput, "package:com.example.game2\nflags=[ DEBUGGABLE ]", nil, "未安装"},
		{gpuDeviceOutput, "package:com.example.game\nPermission Denial", nil, "权限"},
		{gpuDeviceOutput, "package:com.example.game", nil, "调试标志"},
		{gpuDeviceOutput, "", errors.New("device offline"), "device offline"},
	} {
		p := &PerfService{adbRun: func(_ context.Context, args ...string) (string, error) {
			if args[3] == gpuDeviceProbe {
				return tc.device, nil
			}
			return tc.app, tc.err
		}}
		if _, err := p.InspectGPUTarget("USB1", ""); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("want %q got %v", tc.want, err)
		}
	}
}

func TestInspectGPUTargetOnPhone(t *testing.T) {
	serial := os.Getenv("UNITYPERF_TEST_GPU_SERIAL")
	if serial == "" {
		t.Skip("requires an authorized Android phone")
	}
	p := &PerfService{adbRun: adbforward.DefaultRun}
	got, err := p.InspectGPUTarget(serial, os.Getenv("UNITYPERF_TEST_GPU_PACKAGE"))
	if err != nil || got.Serial != serial || got.APILevel < 1 || got.PackageID == "" {
		t.Fatal(got, err)
	}
	t.Logf("%+v", got)
}
