package services

import (
	"cmp"
	"context"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unityperf/internal/adbforward"
	"unityperf/internal/androidenergy"
	"unityperf/internal/upac"
)

type PhoneInfo = upac.PhoneInfo
type PhoneInventory struct {
	Devices  []PhoneInfo `json:"devices"`
	IP       string      `json:"ip"`
	Endpoint string      `json:"endpoint"`
	Error    string      `json:"error"`
	// Wireless lists every wireless ADB link, including offline ones.
	Wireless []WirelessLink `json:"wireless"`
}

type WirelessLink struct {
	Serial string `json:"serial"`
	Online bool   `json:"online"`
	// Phone is the Serial of the entry in Devices that uses this link.
	Phone string `json:"phone"`
}

const phoneProbe = `getprop ro.product.manufacturer; getprop ro.product.model; getprop ro.build.version.release; getprop ro.build.version.sdk; getprop ro.product.cpu.abi; getprop service.adb.tls.port; wm size; head -1 /proc/meminfo; ip -4 -o addr show dev wlan0; echo hardware-id=$(getprop ro.serialno)`

func readPhone(d adbforward.Device, output string) PhoneInfo {
	phone := PhoneInfo{Serial: d.Serial, Model: d.Model}
	lines := strings.Split(strings.ReplaceAll(output, "\r", ""), "\n")
	port := 5555
	if len(lines) >= 6 {
		phone.Brand = lines[0]
		if lines[1] != "" {
			phone.Model = lines[1]
		}
		phone.Android = lines[2]
		phone.SDK = lines[3]
		phone.ABI = lines[4]
		if n, err := strconv.Atoi(lines[5]); err == nil && n > 0 && n <= 65535 {
			port = n
		}
		for _, line := range lines[6:] {
			if _, size, ok := strings.Cut(line, " size:"); ok {
				phone.Screen = strings.TrimSpace(size)
			}
			if strings.HasPrefix(line, "MemTotal:") {
				phone.Memory = strings.TrimSpace(strings.TrimPrefix(line, "MemTotal:"))
			}
			fields := strings.Fields(line)
			for i, field := range fields {
				if field == "inet" && i+1 < len(fields) {
					if addr, err := netip.ParsePrefix(fields[i+1]); err == nil {
						phone.IP = addr.Addr().String()
					}
				}
			}
		}
	}
	if addr, err := netip.ParseAddrPort(d.Serial); err == nil {
		phone.IP = addr.Addr().String()
		phone.Endpoint = addr.String()
	} else if ip, err := netip.ParseAddr(phone.IP); err == nil {
		phone.Endpoint = netip.AddrPortFrom(ip, uint16(port)).String()
	}
	return phone
}

type phoneChip struct {
	soc, gpu string
	attempts int
}

const chipProbe = `echo "soc=$(getprop ro.soc.manufacturer) $(getprop ro.soc.model)"; echo "platform=$(getprop ro.board.platform)"; grep -m1 '^Hardware' /proc/cpuinfo; dumpsys SurfaceFlinger | grep -m1 'GLES:'`

// phoneChip reads the chip once per handset. The inventory is polled while a
// game is being profiled, and dumpsys is too expensive to repeat.
func (p *PerfService) phoneChip(run adbforward.Runner, serial, id string) phoneChip {
	if id == "" || id == "unknown" {
		id = serial
	}
	p.chipMu.Lock()
	defer p.chipMu.Unlock()
	chip := p.chips[id]
	if (chip.soc != "" && chip.gpu != "") || chip.attempts >= 2 {
		return chip
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	out, _ := run(ctx, "-s", serial, "shell", chipProbe)
	next := parsePhoneChip(out)
	next.attempts = chip.attempts + 1
	if p.chips == nil {
		p.chips = make(map[string]phoneChip)
	}
	p.chips[id] = next
	return next
}

func parsePhoneChip(output string) (chip phoneChip) {
	var hardware, platform string
	for line := range strings.Lines(output) {
		line = strings.TrimSpace(line)
		if value, ok := strings.CutPrefix(line, "soc="); ok {
			maker, model, _ := strings.Cut(value, " ")
			if maker == "QTI" {
				maker = "Qualcomm"
			}
			// Android 12 and later. Older versions leave both empty.
			if model = strings.TrimSpace(model); model != "" && model != "unknown" {
				chip.soc = strings.TrimSpace(strings.TrimPrefix(maker, "unknown") + " " + model)
			}
		} else if value, ok := strings.CutPrefix(line, "platform="); ok {
			platform = value
		} else if strings.HasPrefix(line, "Hardware") {
			_, value, _ := strings.Cut(line, ":")
			hardware = strings.TrimSpace(strings.Replace(value, "Qualcomm Technologies, Inc", "Qualcomm", 1))
		} else if _, value, ok := strings.Cut(line, "GLES:"); ok {
			// "Qualcomm, Adreno (TM) 616, OpenGL ES 3.2 V@0502.0"
			if fields := strings.Split(value, ","); len(fields) >= 2 {
				name := strings.Join(strings.Fields(strings.ReplaceAll(fields[1], "(TM)", "")), " ")
				chip.gpu = strings.TrimSpace(strings.TrimSpace(fields[0]) + " " + name)
			}
		}
	}
	chip.soc = cmp.Or(chip.soc, hardware, platform)
	return chip
}

func (p *PerfService) ConnectedPhones() PhoneInventory {
	p.mu.Lock()
	run := p.adbRun
	generation := p.captureGeneration
	serial, host := "", ""
	if p.connectedLocked() && p.sourceFile == "" {
		if p.transport == "adb" {
			serial = p.usbSerial
		} else {
			host = p.liveHost
		}
	}
	p.mu.Unlock()
	result := PhoneInventory{Devices: []PhoneInfo{}, Wireless: []WirelessLink{}}
	if endpoint, err := wirelessEndpoint(host); err == nil {
		result.IP = host
		result.Endpoint = endpoint
	}
	devices, transports, err := adbforward.ListTransports(run)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	owner := make(map[string]int) // Transport to index in Devices.
	// Android may expose a USB and a wireless transport for one handset.
	// Match the hardware id, never a model name or a reused network address.
	byID := make(map[string]int)
	for _, d := range devices {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, err := run(ctx, "-s", d.Serial, "shell", phoneProbe)
		cancel()
		if err != nil {
			out = ""
		}
		phone := readPhone(d, out)
		_, id, found := strings.Cut(out, "hardware-id=")
		id = strings.TrimSpace(id)
		if out != "" {
			chip := p.phoneChip(run, d.Serial, id)
			phone.SoC, phone.GPU = chip.soc, chip.gpu
		}
		if found && id != "" && id != "unknown" {
			if idx, ok := byID[id]; ok {
				prev := result.Devices[idx]
				if phone.Serial == serial || (prev.Serial != serial && phone.Serial == id) {
					prev, phone = phone, prev
				}
				// Preserve the selected transport for logging and the actual wireless port.
				if _, e := netip.ParseAddrPort(phone.Serial); e == nil || prev.Endpoint == "" {
					prev.Endpoint, prev.IP = phone.Endpoint, phone.IP
				}
				result.Devices[idx] = prev
				owner[d.Serial] = idx
				continue
			}
			byID[id] = len(result.Devices)
		}
		owner[d.Serial] = len(result.Devices)
		result.Devices = append(result.Devices, phone)
	}
	for _, t := range transports {
		if !androidenergy.Wireless(t.Serial) {
			continue
		}
		link := WirelessLink{Serial: t.Serial, Online: t.State == "device"}
		if idx, ok := owner[t.Serial]; ok {
			link.Phone = result.Devices[idx].Serial
		}
		result.Wireless = append(result.Wireless, link)
	}
	for _, phone := range result.Devices {
		if (serial != "" && phone.Serial == serial) || (host != "" && phone.IP == host) {
			p.mu.Lock()
			if generation == p.captureGeneration && p.sourceFile == "" && (p.capturePhone == nil || phone.Android != "") {
				snapshot := phone
				p.capturePhone = &snapshot
			}
			p.mu.Unlock()
		}
		if phone.IP != "" && (phone.Serial == serial || phone.IP == host || (host == "" && serial == "" && len(result.Devices) == 1)) {
			result.IP = phone.IP
			result.Endpoint = phone.Endpoint
			break
		}
	}
	return result
}
