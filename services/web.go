//go:build js

package services

import "errors"

// NewWebService 创建网页版使用的服务：只回放，并接收与桌面版相同的事件。
func NewWebService(emit func(name string, data any)) *PerfService {
	p := NewPerfService()
	p.mu.Lock()
	p.replayOnly = true
	p.emit = emit
	p.mu.Unlock()
	return p
}

func revealFile(string) error { return errors.New("网页版不能打开文件夹") }
