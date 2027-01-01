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
	meshConfigTimeout = 10 * time.Second
	meshAckTimeout    = 15 * time.Second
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
// chunks of a pass, then closed with disconnect (research.md R4).
type meshSession struct {
	rw       io.ReadWriteCloser
	NodeNum  uint32
	Channels []meshChannelInfo
	Preset   int32

	msgs chan fromRadio
	stop chan struct{} // closed when the session ends
	done chan struct{} // closed when the reader stopped
	mu   sync.Mutex
	err  error // why the reader stopped
}

// nodeName is the usual Meshtastic node id, !0000000a.
func (s *meshSession) nodeName() string { return fmt.Sprintf("!%08x", s.NodeNum) }

// startMeshSession asks the node for its configuration and waits for it: its
// number and its channels.
func startMeshSession(ctx context.Context, rw io.ReadWriteCloser) (*meshSession, error) {
	s := &meshSession{rw: rw, Preset: -1, msgs: make(chan fromRadio, 64),
		stop: make(chan struct{}), done: make(chan struct{})}
	go s.read()
	nonce := randomMeshID()
	if err := writeMeshFrame(rw, toRadio{WantConfigID: nonce}.encode()); err != nil {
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
		select {
		case s.msgs <- m:
		case <-s.stop:
			return
		}
	}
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
	meshAccepted meshOutcome = iota // queueStatus res 0: sent
	meshDeclined                    // queueStatus res ≠ 0: nothing accepted, try again
	meshLost                        // link cut or no answer after writing: unknown
)

// send writes a text packet on channel index and waits for the node's
// queueStatus of this packet; res is the node's code when declined.
func (s *meshSession) send(ctx context.Context, index int, id uint32, text string) (meshOutcome, int32, error) {
	// Forget the chatter of before: only the answer to this packet counts.
	for drained := false; !drained; {
		select {
		case <-s.msgs:
		default:
			drained = true
		}
	}
	p := meshPacket{To: meshBroadcast, Channel: uint32(index), ID: id, HopLimit: meshHopLimit,
		Portnum: meshTextPort, Payload: []byte(text)}
	if err := writeMeshFrame(s.rw, toRadio{Packet: &p}.encode()); err != nil {
		return meshLost, 0, err
	}
	timer := time.NewTimer(meshAckTimeout)
	defer timer.Stop()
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
				return meshLost, 0, errors.New("le nœud a redémarré")
			case m.Queue != nil && m.Queue.PacketID == id:
				if m.Queue.Res != 0 {
					return meshDeclined, m.Queue.Res, nil
				}
				return meshAccepted, 0, nil
			}
		}
	}
}

// close says goodbye to the node and closes the link.
func (s *meshSession) close() {
	writeMeshFrame(s.rw, toRadio{Disconnect: true}.encode())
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
