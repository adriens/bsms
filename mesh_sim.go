package main

import (
	"bufio"
	"io"
	"net"
	"sync"
)

// simNode is a Meshtastic node in memory (research.md R15): the node of
// bsms demo, and the fake node of the tests, served over TCP on 127.0.0.1.
// It speaks the frames of the stream API, answers want_config with its
// number and channels, accepts text packets with a queueStatus, and keeps
// what it received.
type simNode struct {
	mu       sync.Mutex
	num      uint32
	channels []meshChannelInfo
	preset   int32

	// Failure modes of the tests.
	Unreachable   bool  // the listener refuses connections
	CutAfterWrite bool  // closes the link when a packet arrives, without answer
	Silent        bool  // never answers a packet
	Res           int32 // queueStatus res of the packets, 0: accepted
	Noise         bool  // debug text between the frames, as on a serial port

	received    []meshPacket
	sessions    int
	disconnects int
	current     io.Closer // the client served: a new one cuts it, like meshtasticd
	listener    net.Listener
}

// newSimNode is the node of the demo: LongFast, famille and bsms-prive.
func newSimNode() *simNode {
	return &simNode{num: 0x0000000a, preset: 0, channels: []meshChannelInfo{
		{Index: 0, Role: meshRolePrimary, psk: []byte{1}},
		{Index: 1, Name: "famille", Role: meshRoleSecondary, psk: []byte("cle-de-test-famille")},
		{Index: 2, Name: "bsms-prive", Role: meshRoleSecondary, psk: []byte("cle-de-test-privee")},
	}}
}

// setChannels replaces the channels of the node (channel renamed…).
func (n *simNode) setChannels(list []meshChannelInfo) {
	n.mu.Lock()
	n.channels = list
	n.mu.Unlock()
}

// packets returns the packets received so far.
func (n *simNode) packets() []meshPacket {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]meshPacket(nil), n.received...)
}

func (n *simNode) counts() (sessions, disconnects int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.sessions, n.disconnects
}

func (n *simNode) set(fn func(*simNode)) {
	n.mu.Lock()
	fn(n)
	n.mu.Unlock()
}

// dial connects to the node in memory.
func (n *simNode) dial() (io.ReadWriteCloser, error) {
	n.mu.Lock()
	down := n.Unreachable
	n.mu.Unlock()
	if down {
		return nil, io.ErrClosedPipe
	}
	client, server := net.Pipe()
	go n.serve(server)
	return client, nil
}

// listen serves the node on 127.0.0.1, on a free port; addr is host:port.
func (n *simNode) listen() (addr string, err error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	n.listener = l
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			n.mu.Lock()
			down := n.Unreachable
			n.mu.Unlock()
			if down {
				c.Close()
				continue
			}
			go n.serve(c)
		}
	}()
	return l.Addr().String(), nil
}

func (n *simNode) close() {
	if n.listener != nil {
		n.listener.Close()
	}
	n.mu.Lock()
	if n.current != nil {
		n.current.Close()
	}
	n.mu.Unlock()
}

// serve talks with one client until it leaves.
func (n *simNode) serve(c io.ReadWriteCloser) {
	defer c.Close()
	n.mu.Lock()
	if n.current != nil {
		n.current.Close()
	}
	n.current = c
	n.mu.Unlock()
	var wmu sync.Mutex
	write := func(m fromRadio) bool {
		wmu.Lock()
		defer wmu.Unlock()
		n.mu.Lock()
		noise := n.Noise
		n.mu.Unlock()
		if noise {
			c.Write([]byte("DEBUG | ??:??:?? 12 [Router] bruit du firmware\r\n\x94"))
		}
		return writeMeshFrame(c, m.encode()) == nil
	}
	r := bufio.NewReader(c)
	for {
		frame, err := readMeshFrame(r)
		if err != nil {
			return
		}
		m, err := decodeToRadio(frame)
		if err != nil {
			continue
		}
		n.mu.Lock()
		num, preset, channels := n.num, n.preset, append([]meshChannelInfo(nil), n.channels...)
		cut, silent, res := n.CutAfterWrite, n.Silent, n.Res
		n.mu.Unlock()
		switch {
		case m.Disconnect:
			n.set(func(n *simNode) { n.disconnects++ })
			return
		case m.Packet != nil:
			if cut {
				return
			}
			p := *m.Packet
			if res == 0 {
				n.set(func(n *simNode) { n.received = append(n.received, p) })
			}
			if silent {
				continue
			}
			if !write(fromRadio{Queue: &queueStatus{Res: res, Free: 15, MaxLen: 16, PacketID: p.ID}, Preset: -1}) {
				return
			}
		default:
			n.set(func(n *simNode) { n.sessions++ })
			msgs := []fromRadio{{HasMyInfo: true, MyNodeNum: num, Preset: -1}, {Preset: preset}}
			for i := range channels {
				msgs = append(msgs, fromRadio{Channel: &channels[i], Preset: -1})
			}
			for i := len(channels); i < 8; i++ {
				msgs = append(msgs, fromRadio{Channel: &meshChannelInfo{Index: i}, Preset: -1})
			}
			msgs = append(msgs, fromRadio{HasComplete: true, ConfigCompleteID: m.WantConfigID, Preset: -1})
			for _, fm := range msgs {
				if !write(fm) {
					return
				}
			}
		}
	}
}
