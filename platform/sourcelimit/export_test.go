package sourcelimit

import "net/netip"

// AcquireClosing 是測試用的 Acquire：這條連線被擠掉、或握手完成時被拒時呼叫 onClose，
// 模擬 Middleware 關掉連線、處理者隨即釋放。
func (c *Conns) AcquireClosing(addr netip.Addr, onClose func()) (*Ticket, error) {
	return c.acquire(addr, onClose)
}

// SourceEntries 是連線表的筆數（Stats 的 Sources 只算完成握手的，看不到沒刪掉的空來源）。
func (c *Conns) SourceEntries() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.srcs)
}
