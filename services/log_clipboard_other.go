//go:build !windows

package services

import "errors"

func copyFilesToClipboard(_ []string) error {
	return errors.New("复制文件到剪贴板仅支持 Windows")
}
