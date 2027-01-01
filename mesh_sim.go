package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"time"
)

// simNode is a Meshtastic node in memory (research.md R15): the node of
// bsms demo, and the fake node of the tests, served over TCP on 127.0.0.1.
// It speaks the frames of the stream API, answers want_config with its
// number and channels, accepts text packets with a queueStatus, and keeps
// what it received. For the direct messages (027, research.md R14), it
// has a node list with public keys, checks the key of each direct message
// sent like the firmware, and lets the tests inject received packets.
type simNode struct {
	mu       sync.Mutex
	num      uint32
	key      []byte // public key of the node
	channels []meshChannelInfo
	preset   int32
	nodes    []meshNodeInfo // the NodeDB sent at each session, without the node itself

	// Failure modes of the tests.
	Unreachable   bool  // the listener refuses connections
	CutAfterWrite bool  // closes the link when a packet arrives, without answer
	Silent        bool  // never answers a packet
	Res           int32 // queueStatus res of the packets, 0: accepted
	Noise         bool  // debug text between the frames, as on a serial port
	KickOnConnect bool  // a new client cuts the one served, like meshtasticd
	PKIError      int32 // forced Routing error of the direct messages, 0: checked against the NodeDB
	PKIViaRouting bool  // a key error comes as a ROUTING_APP packet before a queueStatus res 0, not in res

	// Replies answers a direct message accepted, as the node of its
	// destination: text after a delay; ok false for no answer (demo).
	Replies func(p meshPacket) (text string, after time.Duration, ok bool)
	replyID uint32

	received    []meshPacket
	sessions    int
	disconnects int
	heartbeats  int
	current     io.Closer            // the client served
	push        func(fromRadio) bool // writes to the client served, nil without one
	listener    net.Listener
}

// newSimNode is the node of the demo: LongFast, famille and bsms-prive.
func newSimNode() *simNode {
	return &simNode{num: 0x0000000a, key: simKey(0x0000000a), preset: 0, KickOnConnect: true,
		channels: []meshChannelInfo{
			{Index: 0, Role: meshRolePrimary, psk: []byte{1}},
			{Index: 1, Name: "famille", Role: meshRoleSecondary, psk: []byte("cle-de-test-famille")},
			{Index: 2, Name: "bsms-prive", Role: meshRoleSecondary, psk: []byte("cle-de-test-privee")},
		}}
}

// The demo's trusted node (research.md R14) and the wait of its answers.
const demoMeshNode uint32 = 0x00de0001

var (
	demoMeshReplyMin = 5 * time.Second
	demoMeshReplyMax = 20 * time.Second
)

// demoMeshReplies are the fictitious answers of the demo's trusted node.
var demoMeshReplies = []string{
	"Bien reçu, j'arrive.",
	"Oui, tout va bien ici.",
	"Je rappelle ce soir.",
	"D'accord, à demain 8 h.",
}

// newDemoSimNode is the node of the demo with the trusted node « Poche
// (démo) » in its NodeDB, which answers one direct message in two.
func newDemoSimNode() *simNode {
	n := newSimNode()
	n.nodes = []meshNodeInfo{{Num: demoMeshNode, LongName: "Poche (démo)", ShortName: "POCH", PublicKey: simKey(demoMeshNode)}}
	n.Replies = demoMeshReplier()
	return n
}

// demoMeshReplier answers one direct message in two to the demo's trusted
// node, after demoMeshReplyMin to demoMeshReplyMax; reactions get none.
func demoMeshReplier() func(meshPacket) (string, time.Duration, bool) {
	var mu sync.Mutex
	count := 0
	return func(p meshPacket) (string, time.Duration, bool) {
		if p.To != demoMeshNode || p.Emoji != 0 {
			return "", 0, false
		}
		mu.Lock()
		count++
		odd := count%2 == 1
		mu.Unlock()
		if !odd {
			return "", 0, false
		}
		after := demoMeshReplyMin
		if span := demoMeshReplyMax - demoMeshReplyMin; span > 0 {
			after += rand.N(span)
		}
		return demoMeshReplies[rand.IntN(len(demoMeshReplies))], after, true
	}
}

// simKey is the fixed public key of a fictitious node: 32 bytes.
func simKey(num uint32) []byte {
	k := sha256.Sum256(fmt.Appendf(nil, "bsms-sim-%08x", num))
	return k[:]
}

// setNodes replaces the NodeDB of the node, read at the next session.
func (n *simNode) setNodes(list ...meshNodeInfo) {
	n.mu.Lock()
	n.nodes = append([]meshNodeInfo(nil), list...)
	n.mu.Unlock()
}

// announce adds or updates a node of the NodeDB, and sends its node_info to
// the client served, as when a node announces itself.
func (n *simNode) announce(info meshNodeInfo) bool {
	n.mu.Lock()
	found := false
	for i := range n.nodes {
		if n.nodes[i].Num == info.Num {
			n.nodes[i], found = info, true
		}
	}
	if !found {
		n.nodes = append(n.nodes, info)
	}
	push := n.push
	n.mu.Unlock()
	return push != nil && push(fromRadio{NodeInfo: &info, Preset: -1})
}

// inject pushes a packet received from the mesh to the client served;
// false without a client.
func (n *simNode) inject(p meshPacket) bool {
	n.mu.Lock()
	push := n.push
	n.mu.Unlock()
	return push != nil && push(fromRadio{Packet: &p, Preset: -1})
}

// dm is a direct message of the node from, encrypted with its public key
// as the firmware delivers it; reply is the packet answered, 0 for none.
func (n *simNode) dm(from, id uint32, text string, reply uint32) meshPacket {
	n.mu.Lock()
	defer n.mu.Unlock()
	var key []byte
	for _, node := range n.nodes {
		if node.Num == from {
			key = node.PublicKey
		}
	}
	return meshPacket{From: from, To: n.num, ID: id, HopLimit: meshHopLimit, WantAck: true, Portnum: meshTextPort,
		Payload: []byte(text), PublicKey: key, PKIEncrypted: true, ReplyID: reply}
}

// answer schedules the answer of Replies to a direct message accepted.
func (n *simNode) answer(p meshPacket) {
	n.mu.Lock()
	replies := n.Replies
	n.mu.Unlock()
	if replies == nil || p.To == meshBroadcast || p.Portnum != meshTextPort {
		return
	}
	text, after, ok := replies(p)
	if !ok {
		return
	}
	time.AfterFunc(after, func() {
		n.mu.Lock()
		n.replyID++
		id := 0x5e000000 + n.replyID
		n.mu.Unlock()
		n.inject(n.dm(p.To, id, text, p.ID))
	})
}

// heartbeatCount is the number of heartbeats received.
func (n *simNode) heartbeatCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.heartbeats
}

// pkiError is the Routing error of a direct message, as the firmware finds
// it: no key known for the destination, or another key than the one given.
func (n *simNode) pkiError(p meshPacket) int32 {
	if n.PKIError != 0 {
		return n.PKIError
	}
	if !p.PKIEncrypted {
		return 0
	}
	for _, node := range n.nodes {
		if node.Num != p.To {
			continue
		}
		switch {
		case len(node.PublicKey) == 0:
			return meshPKISendFailPublicKey
		case len(p.PublicKey) > 0 && !bytes.Equal(p.PublicKey, node.PublicKey):
			return meshPKIFailed
		}
		return 0
	}
	return meshPKISendFailPublicKey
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
	n.mu.Lock()
	if n.current != nil && n.KickOnConnect {
		n.current.Close()
	}
	n.current, n.push = c, write
	n.mu.Unlock()
	defer n.set(func(n *simNode) {
		if n.current == c {
			n.current, n.push = nil, nil
		}
	})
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
		num, key, preset, channels := n.num, n.key, n.preset, append([]meshChannelInfo(nil), n.channels...)
		nodes := append([]meshNodeInfo(nil), n.nodes...)
		cut, silent, res, viaRouting := n.CutAfterWrite, n.Silent, n.Res, n.PKIViaRouting
		var pki int32
		if m.Packet != nil && m.Packet.To != meshBroadcast {
			pki = n.pkiError(*m.Packet)
		}
		n.mu.Unlock()
		switch {
		case m.Disconnect:
			n.set(func(n *simNode) { n.disconnects++ })
			return
		case m.Heartbeat:
			n.set(func(n *simNode) { n.heartbeats++ })
		case m.Packet != nil:
			if cut {
				return
			}
			p := *m.Packet
			if res == 0 && pki != 0 && !viaRouting {
				res = pki
			}
			if res == 0 && pki == 0 {
				n.set(func(n *simNode) { n.received = append(n.received, p) })
				n.answer(p)
			}
			if silent {
				continue
			}
			if pki != 0 && viaRouting {
				nak := meshPacket{From: num, To: num, ID: p.ID + 1, Portnum: meshRoutingPort, RequestID: p.ID,
					Payload: encodeRoutingError(pki)}
				if !write(fromRadio{Packet: &nak, Preset: -1}) {
					return
				}
			}
			if !write(fromRadio{Queue: &queueStatus{Res: res, Free: 15, MaxLen: 16, PacketID: p.ID}, Preset: -1}) {
				return
			}
		default:
			n.set(func(n *simNode) { n.sessions++ })
			msgs := []fromRadio{{HasMyInfo: true, MyNodeNum: num, Preset: -1},
				{NodeInfo: &meshNodeInfo{Num: num, LongName: "bsms", ShortName: "bsms", PublicKey: key}, Preset: -1}}
			for i := range nodes {
				msgs = append(msgs, fromRadio{NodeInfo: &nodes[i], Preset: -1})
			}
			msgs = append(msgs, fromRadio{Preset: preset})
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
