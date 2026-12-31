// Package iosusbtest imitates usbmuxd with one iPhone attached.
package iosusbtest

import (
	"encoding/binary"
	"io"
	"net"
	"sync"

	"unityperf/internal/iosusb"
)

const Serial = "00008110-000A1B2C3D4E5F60"

// Server forwards connections to ports of the imaginary phone.
type Server struct {
	mu       sync.Mutex
	listener net.Listener
	id       int
	plugged  bool
	ports    map[int]string
	Dialed   []int // Every port a client asked for.
}

// Start listens on address, for example "127.0.0.1:0".
func Start(address string) (*Server, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	s := &Server{listener: listener, id: 3, plugged: true, ports: map[int]string{}}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s, nil
}

func (s *Server) Address() string { return s.listener.Addr().String() }
func (s *Server) Close()          { s.listener.Close() }

// Forward makes port on the phone lead to a local address. An empty address
// closes the port again.
func (s *Server) Forward(port int, address string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if address == "" {
		delete(s.ports, port)
	} else {
		s.ports[port] = address
	}
}

// Plug connects or removes the cable. Each connection gets a new device ID.
func (s *Server) Plug(in bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in && !s.plugged {
		s.id++
	}
	s.plugged = in
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	var head [16]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return
	}
	body := make([]byte, binary.LittleEndian.Uint32(head[:])-16)
	if _, err := io.ReadFull(conn, body); err != nil {
		return
	}
	message, err := iosusb.DecodePlist(body)
	if err != nil {
		return
	}
	reply := func(value map[string]any) {
		data := iosusb.EncodePlist(value)
		binary.LittleEndian.PutUint32(head[:], uint32(16+len(data)))
		_, _ = conn.Write(append(head[:], data...))
	}
	s.mu.Lock()
	id, plugged := s.id, s.plugged
	s.mu.Unlock()
	switch message["MessageType"] {
	case "ListDevices":
		list := []any{}
		if plugged {
			device := func(id int, serial, kind string) map[string]any {
				return map[string]any{"DeviceID": id, "MessageType": "Attached",
					"Properties": map[string]any{"ConnectionType": kind, "SerialNumber": serial, "DeviceID": id}}
			}
			list = append(list, device(id, Serial, "USB"), device(id+100, "WIFI", "Network"))
		}
		reply(map[string]any{"DeviceList": list})
	case "Connect":
		swapped, _ := message["PortNumber"].(int)
		port := (swapped&0xff)<<8 | swapped>>8
		s.mu.Lock()
		target := s.ports[port]
		s.Dialed = append(s.Dialed, port)
		s.mu.Unlock()
		result := func(number int) { reply(map[string]any{"MessageType": "Result", "Number": number}) }
		switch {
		case !plugged || message["DeviceID"] != id:
			result(2)
		case port == 62078:
			result(0)
			lockdown(conn)
		case target == "":
			result(3)
		default:
			phone, err := net.Dial("tcp", target)
			if err != nil {
				result(3)
				return
			}
			defer phone.Close()
			result(0)
			go func() { _, _ = io.Copy(phone, conn); phone.Close() }()
			_, _ = io.Copy(conn, phone)
		}
	}
}

func lockdown(conn net.Conn) {
	var size uint32
	if binary.Read(conn, binary.BigEndian, &size) != nil {
		return
	}
	if _, err := io.CopyN(io.Discard, conn, int64(size)); err != nil {
		return
	}
	data := iosusb.EncodePlist(map[string]any{"Request": "GetValue", "Value": map[string]any{
		"DeviceName": "测试 <iPhone> & 1", "ProductType": "iPhone14,2", "ProductVersion": "17.2", "PasswordProtected": true}})
	_, _ = conn.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(data))), data...))
}
