package unityprofiler

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

// Remote Frame Debugger protocol in the Tuanjie 2022 Weixin player.
var frameDebugCommandID = MessageID{0x30, 0xc5, 0xc0, 0xea, 0xe2, 0x30, 0x94, 0x84, 0x49, 0xaa, 0xeb, 0x93, 0x55, 0x4d, 0xfb, 0x34}
var frameDebugReplyID = MessageID{0xf8, 0x44, 0xc8, 0xbe, 0x47, 0xd4, 0x24, 0xab, 0x08, 0x8a, 0x45, 0x5f, 0xe6, 0x34, 0x7b, 0xe7}

type RenderEvent struct {
	Name string `json:"name"`
	Kind uint32 `json:"kind"`
}

func supportedDebugVersion(v uint32) bool { return v == 21 || v == 22 }

func decodeRenderEvents(body []byte) ([]RenderEvent, error) {
	if len(body) < 24 || !supportedDebugVersion(binary.LittleEndian.Uint32(body)) || binary.LittleEndian.Uint32(body[4:]) != 5 {
		return nil, errors.New("无法解析 Frame Debugger 事件列表")
	}
	n := int(binary.LittleEndian.Uint32(body[20:]))
	if n > 100000 || n > (len(body)-24)/8 {
		return nil, errors.New("渲染事件数量异常")
	}
	pos := 24
	events := make([]RenderEvent, 0, n)
	for i := 0; i < n; i++ {
		pos = (pos + 3) &^ 3
		if pos+8 > len(body) {
			return nil, errors.New("事件记录截断")
		}
		size := int(binary.LittleEndian.Uint32(body[pos:]))
		pos += 4
		if size > len(body)-pos-4 {
			return nil, errors.New("渲染事件名称越界")
		}
		name := string(body[pos : pos+size])
		pos += size
		kind := binary.LittleEndian.Uint32(body[pos:])
		pos += 4
		events = append(events, RenderEvent{name, kind})
	}
	return events, nil
}
func (s *Session) writeDebugCommand(conn net.Conn, op uint32, args ...uint32) error {
	data := make([]byte, 8+4*len(args))
	for i, v := range args {
		binary.LittleEndian.PutUint32(data[8+4*i:], v)
	}
	version := s.debugVersion
	if version == 0 {
		version = 22
	}
	binary.LittleEndian.PutUint32(data[:], version)
	binary.LittleEndian.PutUint32(data[4:], op)
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	defer conn.SetWriteDeadline(time.Time{})
	return WriteMessage(conn, frameDebugCommandID, data[:])
}
func (s *Session) CaptureRenderEvents(ctx context.Context) ([]RenderEvent, error) {
	return s.captureRenderEvents(ctx, false)
}
func (s *Session) BeginRenderDebug(ctx context.Context) ([]RenderEvent, error) {
	return s.captureRenderEvents(ctx, true)
}
func (s *Session) captureRenderEvents(ctx context.Context, hold bool) ([]RenderEvent, error) {
	s.mu.Lock()
	conn := s.conn
	if conn == nil {
		s.mu.Unlock()
		return nil, ErrNotConnected
	}
	if s.debugReply != nil || s.debugConn == conn {
		s.mu.Unlock()
		return nil, errors.New("正在抓取渲染事件")
	}
	reply := make(chan []byte, 1)
	s.debugDetail = nil
	s.debugReply = reply
	done := s.done
	err := s.writeDebugCommand(conn, 0)
	s.mu.Unlock()
	keep := false
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.conn == conn && !keep {
			if e := s.writeDebugCommand(conn, 1); e != nil {
				_ = conn.Close()
			}
		}
		s.debugReply = nil
	}()
	if err != nil {
		return nil, err
	}
	retried := false
	for {
		select {
		case <-ctx.Done():
			return nil, errors.New("Player 未在限时内返回渲染事件，请确认该 Player 支持远程 Frame Debugger")
		case <-done:
			return nil, ErrNotConnected
		case body := <-reply:
			if len(body) < 8 {
				return nil, errors.New("Frame Debugger 回包截断")
			}
			version := binary.LittleEndian.Uint32(body)
			if binary.LittleEndian.Uint32(body[4:]) == 7 {
				reason := "Player 明确拒绝了 Frame Debugger 请求"
				if len(body) >= 12 {
					n := int(binary.LittleEndian.Uint32(body[8:]))
					if n > 0 && n <= len(body)-12 {
						reason = string(body[12 : 12+n])
					}
				}
				var player, editor uint32
				parsed, _ := fmt.Sscanf(reason, "Incompatible Frame Debugger versions - player version was %d, editor version was %d", &player, &editor)
				if !retried && parsed == 2 && supportedDebugVersion(player) && player != editor {
					s.mu.Lock()
					if s.conn != conn {
						s.mu.Unlock()
						return nil, ErrNotConnected
					}
					s.debugVersion = player
					err = s.writeDebugCommand(conn, 0)
					s.mu.Unlock()
					if err != nil {
						return nil, err
					}
					retried = true
					continue
				}
				return nil, fmt.Errorf("Player 拒绝抓帧：%s", reason)
			}
			if !supportedDebugVersion(version) {
				return nil, fmt.Errorf("不支持的 Frame Debugger 协议版本 %d", version)
			}
			events, err := decodeRenderEvents(body)
			if err == nil && hold && len(events) > 0 {
				s.mu.Lock()
				if s.conn == conn {
					s.debugVersion = version
					s.debugConn = conn
					s.debugCount = len(events)
					keep = true
				}
				s.mu.Unlock()
			}
			return events, err
		}
	}
}
func (s *Session) receiveRenderEvents(conn net.Conn, msg Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != conn || len(msg.Body) < 8 {
		return
	}
	if supportedDebugVersion(binary.LittleEndian.Uint32(msg.Body)) && binary.LittleEndian.Uint32(msg.Body[4:]) == 6 {
		if s.debugReply != nil || s.debugConn == conn {
			s.debugDetail = msg.Body
		}
		return
	}
	if s.debugReply == nil {
		return
	}
	if binary.LittleEndian.Uint32(msg.Body[4:]) != 5 && binary.LittleEndian.Uint32(msg.Body[4:]) != 7 {
		return
	}
	select {
	case s.debugReply <- msg.Body:
	default:
	}
}

func (s *Session) SetRenderLimit(limit int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil || s.conn != s.debugConn {
		return errors.New("渲染调试会话已结束")
	}
	if limit < 1 || limit > s.debugCount {
		return errors.New("事件位置超出范围")
	}
	return s.writeDebugCommand(s.conn, 2, uint32(limit))
}
func (s *Session) EndRenderDebug() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil || s.conn != s.debugConn {
		return nil
	}
	s.debugDetail = nil
	s.debugConn = nil
	err := s.writeDebugCommand(s.conn, 1)
	if err != nil {
		_ = s.conn.Close()
	}
	return err
}
