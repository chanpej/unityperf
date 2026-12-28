package gpucounters

import (
	"cmp"
	"fmt"
	"strings"
)

// Vendor is the GPU family of a phone.
type Vendor string

const (
	Adreno  Vendor = "Adreno"
	Mali    Vendor = "Mali"
	PowerVR Vendor = "PowerVR"
)

// program is the tool's file name on the phone.
func (v Vendor) program() string {
	if v == Adreno {
		return "sdpcli"
	}
	return "gpuprobe"
}

// The device node decides; the rest covers phones that hide it.
const vendorProbe = `ls /dev/kgsl-3d0 /dev/mali0 2>/dev/null; echo "egl=$(getprop ro.hardware.egl)"; dumpsys SurfaceFlinger 2>/dev/null | grep -m1 'GLES:'; echo "busy=$(pidof sdpcli sdpservice gpuprobe)"`

// parseVendor also returns the model, such as "Mali-G77 MC9", or just the
// vendor when the phone does not tell.
func parseVendor(output string) (vendor Vendor, model string, busy bool, err error) {
	var gles string
	for line := range strings.Lines(output) {
		line = strings.TrimSpace(line)
		if pids, ok := strings.CutPrefix(line, "busy="); ok {
			busy = strings.TrimSpace(pids) != ""
		} else if _, name, ok := strings.Cut(line, "GLES:"); ok {
			gles = strings.TrimSpace(name)
		}
	}
	text := strings.ToLower(output)
	for _, candidate := range []struct {
		vendor Vendor
		signs  []string
	}{
		{Adreno, []string{"/dev/kgsl-3d0"}},
		{Mali, []string{"/dev/mali0"}},
		{Adreno, []string{"adreno"}},
		{Mali, []string{"mali", "immortalis"}},
		{PowerVR, []string{"powervr", "imagination", "img "}},
	} {
		for _, sign := range candidate.signs {
			if strings.Contains(text, sign) {
				return candidate.vendor, cmp.Or(modelName(gles), string(candidate.vendor)), busy, nil
			}
		}
	}
	if gles == "" {
		return "", "", busy, fmt.Errorf("无法识别这台手机的 GPU，目前支持 Adreno、Mali 和 PowerVR")
	}
	return "", "", busy, fmt.Errorf("暂不支持这台手机的 GPU：%s。目前支持 Adreno、Mali 和 PowerVR", gles)
}

// modelName reads "ARM, Mali-G77 MC9, OpenGL ES 3.2 v1.r32p1".
func modelName(gles string) string {
	fields := strings.Split(gles, ",")
	if len(fields) < 2 {
		return ""
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(fields[1], "(TM)", "")), " ")
}
