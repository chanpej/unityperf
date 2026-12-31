//go:build !windows

package iosusb

// Present is only needed where Apple's service is a separate installation.
func Present() bool { return false }
