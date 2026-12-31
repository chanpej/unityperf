package iosusb

import "testing"

func TestIsPhoneID(t *testing.T) {
	for id, want := range map[string]bool{
		`USB\VID_05AC&PID_12A8\0000811000A1B2C3`:    true,
		`usb\vid_05ac&pid_12ab&mi_01\6&1a2b&0&0001`: true,
		`USB\VID_05AC&PID_024F\5&1&0&2`:             false,
		`USB\VID_22D9&PID_2765\ABC`:                 false,
	} {
		if isPhoneID(id) != want {
			t.Errorf("%s: want %v", id, want)
		}
	}
	Present() // Must end on any machine, with or without a phone.
}
