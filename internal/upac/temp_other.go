//go:build !windows

package upac

import "os"

// createTemporary opens a file that has no name left and goes away when closed.
func createTemporary(dir string) (*os.File, error) {
	path, err := temporaryName(dir)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0600)
	os.Remove(path)
	return file, err
}
