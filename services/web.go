//go:build js

package services

import "errors"

// SetEmitter 让网页版接收与桌面版相同的事件。
func (p *PerfService) SetEmitter(emit func(name string, data any)) {
	p.mu.Lock()
	p.emit = emit
	p.mu.Unlock()
}

func revealFile(string) error { return errors.New("网页版不能打开文件夹") }
