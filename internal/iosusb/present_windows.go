package iosusb

import (
	"strings"

	"golang.org/x/sys/windows"
)

// Present reports whether Windows sees an iPhone or iPad on a cable, whether or
// not Apple's service does.
func Present() bool {
	set, err := windows.SetupDiGetClassDevsEx(nil, "USB", 0, windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return false
	}
	defer set.Close()
	for i := 0; ; i++ {
		device, err := set.EnumDeviceInfo(i)
		if err != nil { // Usually ERROR_NO_MORE_ITEMS.
			return false
		}
		if id, err := set.DeviceInstanceID(device); err == nil && isPhoneID(id) {
			return true
		}
	}
}

// Apple's phones, tablets and iPods use product IDs 0x12xx; its keyboards,
// mice and adapters do not.
func isPhoneID(id string) bool {
	return strings.HasPrefix(strings.ToUpper(id), `USB\VID_05AC&PID_12`)
}
