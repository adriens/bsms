package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"syscall"
	"time"
)

// Frames of the Meshtastic stream API, the same over TCP and serial
// (research.md R2): 0x94 0xC3, length on 2 bytes big-endian, protobuf.
const (
	meshStart1   = 0x94
	meshStart2   = 0xC3
	meshMaxFrame = 512
)

// Delays of a session (research.md R4, R5); variables for the tests.
var (
	meshConfigTimeout  = 10 * time.Second
	meshAckTimeout     = 15 * time.Second
	meshHeartbeatEvery = 5 * time.Minute // without traffic, on a permanent session (027)
)

func writeMeshFrame(w io.Writer, payload []byte) error {
	if len(payload) > meshMaxFrame {
		return fmt.Errorf("trame mesh trop longue : %d octets", len(payload))
	}
	frame := make([]byte, 4, 4+len(payload))
	frame[0], frame[1] = meshStart1, meshStart2
	binary.BigEndian.PutUint16(frame[2:], uint16(len(payload)))
	_, err := w.Write(append(frame, payload...))
	return err
}

// readMeshFrame returns the next frame, skipping what is not one: the
// firmware writes its debug text between the frames on the serial port.
func readMeshFrame(r *bufio.Reader) ([]byte, error) {
	for {
		b, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if b != meshStart1 {
			continue
		}
		next, err := r.Peek(1)
		if err != nil {
			return nil, err
		}
		if next[0] != meshStart2 {
			continue
		}
		r.ReadByte()
		var size [2]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return nil, err
		}
		n := int(binary.BigEndian.Uint16(size[:]))
		if n > meshMaxFrame {
			continue // not a frame: resynchronise
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(r, payload); err != nil {
			return nil, err
		}
		return payload, nil
	}
}

// meshUnreachableError: the node could not be reached or configured, nothing
// was written (chunks stay pending).
type meshUnreachableError struct {
	addr  string
	cause error
}

func (e meshUnreachableError) Error() string {
	return fmt.Sprintf("nœud injoignable (%s : %s)", e.addr, meshCause(e.cause))
}

func (e meshUnreachableError) Unwrap() error { return e.cause }

// meshCause is a short French cause of a link error.
func meshCause(err error) string {
	var se meshSerialError
	switch {
	case errors.As(err, &se):
		return se.Error()
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connexion refusée"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, errMeshTimeout):
		return "délai dépassé"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "hôte injoignable"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed):
		return "connexion fermée par le nœud"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "nom inconnu"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "délai dépassé"
	}
	return err.Error()
}

var errMeshTimeout = errors.New("délai dépassé")

// dialMesh opens the link to the node: serial port or TCP.
func dialMesh(ctx context.Context, addr meshAddr, timeout time.Duration) (io.ReadWriteCloser, error) {
	if addr.Serial {
		return openMeshSerial(addr.Path)
	}
	d := net.Dialer{Timeout: timeout}
	return d.DialContext(ctx, "tcp", addr.Host)
}

// meshSession is one connection to the node: configured, then used for the
// chunks of a pass and closed with disconnect (025), or kept by serve to
// receive too (027, research.md R4).
type meshSession struct {
	rw       io.ReadWriteCloser
	NodeNum  uint32
	Channels []meshChannelInfo
	Preset   int32
	Nodes    []meshNodeInfo // the NodeDB read with the configuration, the node itself included

	msgs chan fromRadio // answers to the packets sent: queueStatus, routing, reboot
	stop chan struct{}  // closed when the session ends
	done chan struct{}  // closed when the reader stopped
	mu   sync.Mutex
	err  error // why the reader stopped

	// What the node receives goes to the hooks of listen; until then, it
	// waits in pending (the NodeDB of the configuration goes to nodes).
	hmu        sync.Mutex
	configured bool
	nodes      []meshNodeInfo
	pending    []fromRadio
	onPacket   func(meshPacket)
	onNode     func(meshNodeInfo)

	wmu       sync.Mutex
	lastWrite time.Time
}

// meshMaxPending bounds what waits for the hooks.
const meshMaxPending = 256

// nodeName is the usual Meshtastic node id, !0000000a.
func (s *meshSession) nodeName() string { return meshNodeID(s.NodeNum) }

// startMeshSession asks the node for its configuration and waits for it: its
// number and its channels.
func startMeshSession(ctx context.Context, rw io.ReadWriteCloser) (*meshSession, error) {
	s := &meshSession{rw: rw, Preset: -1, msgs: make(chan fromRadio, 64),
		stop: make(chan struct{}), done: make(chan struct{})}
	go s.read()
	nonce := randomMeshID()
	if err := s.write(toRadio{WantConfigID: nonce}); err != nil {
		s.abort()
		return nil, err
	}
	timer := time.NewTimer(meshConfigTimeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			s.abort()
			return nil, ctx.Err()
		case <-timer.C:
			s.abort()
			return nil, errMeshTimeout
		case <-s.done:
			s.abort()
			return nil, s.readErr()
		case m := <-s.msgs:
			switch {
			case m.HasMyInfo:
				s.NodeNum = m.MyNodeNum
			case m.Channel != nil:
				s.Channels = append(s.Channels, *m.Channel)
			case m.Preset >= 0:
				s.Preset = m.Preset
			case m.HasComplete && m.ConfigCompleteID == nonce:
				s.hmu.Lock()
				s.configured, s.Nodes = true, s.nodes
				s.hmu.Unlock()
				return s, nil
			}
		}
	}
}

func (s *meshSession) read() {
	defer close(s.done)
	r := bufio.NewReader(s.rw)
	for {
		frame, err := readMeshFrame(r)
		if err != nil {
			s.mu.Lock()
			s.err = err
			s.mu.Unlock()
			return
		}
		m, err := decodeFromRadio(frame)
		if err != nil {
			continue // a damaged frame is skipped
		}
		if s.received(m) {
			continue
		}
		s.hmu.Lock()
		configured := s.configured
		s.hmu.Unlock()
		if !configured {
			select {
			case s.msgs <- m:
			case <-s.stop:
				return
			}
			continue
		}
		if m.Rebooted {
			s.mu.Lock()
			s.err = errMeshRebooted
			s.mu.Unlock()
		}
		// Nobody may be waiting on a permanent session: drop when full,
		// send empties it first.
		select {
		case s.msgs <- m:
		default:
		}
		if m.Rebooted {
			return
		}
	}
}

var errMeshRebooted = errors.New("le nœud a redémarré")

// received hands a packet or a node_info to the hooks, or keeps it for
// them; false for the other messages, and the answers to the packets sent.
func (s *meshSession) received(m fromRadio) bool {
	if m.Packet != nil && m.Packet.Portnum == meshRoutingPort && m.Packet.RequestID != 0 {
		return false
	}
	if m.Packet == nil && m.NodeInfo == nil {
		return false
	}
	s.hmu.Lock()
	defer s.hmu.Unlock()
	switch {
	case !s.configured && m.NodeInfo != nil:
		s.nodes = append(s.nodes, *m.NodeInfo)
	case s.onPacket == nil:
		if len(s.pending) < meshMaxPending {
			s.pending = append(s.pending, m)
		}
	default:
		s.deliver(m)
	}
	return true
}

func (s *meshSession) deliver(m fromRadio) {
	if m.Packet != nil {
		s.onPacket(*m.Packet)
	} else {
		s.onNode(*m.NodeInfo)
	}
}

// listen sets the hooks of what the node receives, called by the reader
// in order: the packets received, and the node_info of the NodeDB. A hook
// must not send on the session: the reader waits for it.
func (s *meshSession) listen(onPacket func(meshPacket), onNode func(meshNodeInfo)) {
	s.hmu.Lock()
	defer s.hmu.Unlock()
	s.onPacket, s.onNode = onPacket, onNode
	for _, m := range s.pending {
		s.deliver(m)
	}
	s.pending = nil
}

// lost is closed when the link is cut.
func (s *meshSession) lost() <-chan struct{} { return s.done }

// write sends a message to the node.
func (s *meshSession) write(m toRadio) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.lastWrite = time.Now()
	return writeMeshFrame(s.rw, m.encode())
}

// keepAlive sends a heartbeat after meshHeartbeatEvery without writing, so
// that the node keeps the client.
func (s *meshSession) keepAlive() error {
	s.wmu.Lock()
	idle := time.Since(s.lastWrite)
	s.wmu.Unlock()
	if idle < meshHeartbeatEvery {
		return nil
	}
	return s.write(toRadio{Heartbeat: true})
}

func (s *meshSession) readErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		return io.EOF
	}
	return s.err
}

// meshOutcome is the result of writing a chunk (research.md R5).
type meshOutcome int

const (
	meshAccepted   meshOutcome = iota // queueStatus res 0: sent
	meshDeclined                      // queueStatus res ≠ 0: nothing accepted, try again
	meshLost                          // link cut or no answer after writing: unknown
	meshKeyRefused                    // direct message: the key of the node refused, never try again (027)
)

// meshKeyCause is the cause of a direct message refused for its key.
const meshKeyCause = "clé du nœud refusée"

// isMeshKeyError tells the Routing errors of a public key (research.md R3).
func isMeshKeyError(code int32) bool {
	return code == meshPKIFailed || code == meshPKIUnknownPubkey || code == meshPKISendFailPublicKey
}

// send writes a text packet on channel index and waits for the node's
// queueStatus of this packet; res is the node's code when declined.
func (s *meshSession) send(ctx context.Context, index int, id uint32, text string) (meshOutcome, int32, error) {
	return s.sendPacket(ctx, meshPacket{To: meshBroadcast, Channel: uint32(index), ID: id, HopLimit: meshHopLimit,
		Portnum: meshTextPort, Payload: []byte(text)})
}

// sendDirect writes a direct message to the node dest, encrypted with the
// key kept by bsms (research.md R3); replyID and emoji make a reaction or
// an answer.
func (s *meshSession) sendDirect(ctx context.Context, dest uint32, key []byte, id uint32, text string, replyID uint32,
	emoji bool) (meshOutcome, int32, error) {
	p := meshPacket{To: dest, ID: id, HopLimit: meshHopLimit, WantAck: true, Portnum: meshTextPort,
		Payload: []byte(text), PublicKey: key, PKIEncrypted: true, ReplyID: replyID}
	if emoji {
		p.Emoji = 1
	}
	return s.sendPacket(ctx, p)
}

// sendPacket writes p and waits for the node's queueStatus of it. A direct
// message refused for its key, by res or by a routing error of the node
// before it, is meshKeyRefused.
func (s *meshSession) sendPacket(ctx context.Context, p meshPacket) (meshOutcome, int32, error) {
	id := p.ID
	// Forget the chatter of before: only the answer to this packet counts.
	for drained := false; !drained; {
		select {
		case <-s.msgs:
		default:
			drained = true
		}
	}
	if err := s.write(toRadio{Packet: &p}); err != nil {
		return meshLost, 0, err
	}
	timer := time.NewTimer(meshAckTimeout)
	defer timer.Stop()
	direct := p.To != meshBroadcast
	var routing int32
	for {
		select {
		case <-ctx.Done():
			return meshLost, 0, ctx.Err()
		case <-timer.C:
			return meshLost, 0, errMeshTimeout
		case <-s.done:
			return meshLost, 0, s.readErr()
		case m := <-s.msgs:
			switch {
			case m.Rebooted:
				return meshLost, 0, errMeshRebooted
			case m.Packet != nil && m.Packet.RequestID == id:
				if code, ok := routingError(*m.Packet); ok && direct {
					routing = code
				}
			case m.Queue != nil && m.Queue.PacketID == id:
				switch res := m.Queue.Res; {
				case direct && isMeshKeyError(res):
					return meshKeyRefused, res, nil
				case res != 0:
					return meshDeclined, res, nil
				case routing != 0:
					return meshKeyRefused, routing, nil
				}
				return meshAccepted, 0, nil
			}
		}
	}
}

// close says goodbye to the node and closes the link.
func (s *meshSession) close() {
	s.write(toRadio{Disconnect: true})
	s.abort()
}

// abort closes the link and waits for the reader.
func (s *meshSession) abort() {
	close(s.stop)
	s.rw.Close()
	<-s.done
}

// randomMeshID is a random non-zero 32-bit id.
func randomMeshID() uint32 {
	var b [4]byte
	for {
		rand.Read(b[:])
		if id := binary.BigEndian.Uint32(b[:]); id != 0 {
			return id
		}
	}
}
