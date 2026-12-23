//go:build !windows

package upac

import "os"

func openShared(path string) (*os.File, error) { return os.Open(path) }
