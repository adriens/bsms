package main

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
)

// The few Meshtastic messages bsms needs, coded by hand with protowire
// (research.md R1). Unknown fields are skipped, so that other firmware
// versions still work; the key of a channel (psk) is never read (FR-016).

const (
	meshBroadcast   = 0xFFFFFFFF // MeshPacket.to of a channel message
	meshTextPort    = 1          // PortNum TEXT_MESSAGE_APP
	meshRoutingPort = 5          // PortNum ROUTING_APP: acks and errors of the node
	meshMaxPayload  = 233        // bytes of a text message (234 is refused)
	meshHopLimit    = 3
)

// Routing errors of the firmware about public keys (027, research.md R3).
const (
	meshPKIFailed            = 34 // the key given is not the one of the node
	meshPKIUnknownPubkey     = 35
	meshPKISendFailPublicKey = 39 // no key known for the destination
)

// Channel roles of the node.
const (
	meshRoleDisabled  = 0
	meshRolePrimary   = 1
	meshRoleSecondary = 2
)

// meshPacket is a packet sent to, or read from, the node.
type meshPacket struct {
	From         uint32
	To           uint32
	Channel      uint32
	ID           uint32
	RxTime       uint32
	HopLimit     uint32
	WantAck      bool
	ViaMQTT      bool
	PublicKey    []byte // key of the sender (received) or of the destination (sent)
	PKIEncrypted bool
	Portnum      uint32
	Payload      []byte
	RequestID    uint32 // ROUTING_APP: the packet acknowledged
	ReplyID      uint32 // the message answered
	Emoji        uint32 // 1: a reaction, the payload is the emoji
}

// meshNodeInfo is a node of the node's list (NodeInfo and its User).
type meshNodeInfo struct {
	Num       uint32
	LongName  string
	ShortName string
	PublicKey []byte
}

// toRadio is a message to the node: one of its fields is set.
type toRadio struct {
	Packet       *meshPacket
	WantConfigID uint32
	Disconnect   bool
	Heartbeat    bool
}

// meshChannelInfo is a channel of the node, without its key.
type meshChannelInfo struct {
	Index int
	Name  string
	Role  int
	psk   []byte // only written by the fake node, to check that it is never read
}

// queueStatus tells whether the node accepted a packet: Res 0 is accepted.
type queueStatus struct {
	Res      int32
	Free     uint32
	MaxLen   uint32
	PacketID uint32
}

// fromRadio is a message of the node; the unused ones are left empty.
type fromRadio struct {
	MyNodeNum        uint32
	HasMyInfo        bool
	Channel          *meshChannelInfo
	ConfigCompleteID uint32
	HasComplete      bool
	Rebooted         bool
	Queue            *queueStatus
	Packet           *meshPacket   // a packet received by the node
	NodeInfo         *meshNodeInfo // a node of its list
	Preset           int32         // LoRa modem preset, -1 if not in this message
}

var errMeshProto = errors.New("message du nœud illisible")

func (p meshPacket) encode() []byte {
	var data []byte
	data = protowire.AppendTag(data, 1, protowire.VarintType)
	data = protowire.AppendVarint(data, uint64(p.Portnum))
	data = protowire.AppendTag(data, 2, protowire.BytesType)
	data = protowire.AppendBytes(data, p.Payload)
	for _, f := range []struct {
		num protowire.Number
		v   uint32
	}{{6, p.RequestID}, {7, p.ReplyID}, {8, p.Emoji}} {
		if f.v != 0 {
			data = protowire.AppendTag(data, f.num, protowire.Fixed32Type)
			data = protowire.AppendFixed32(data, f.v)
		}
	}

	var b []byte
	if p.From != 0 {
		b = protowire.AppendTag(b, 1, protowire.Fixed32Type)
		b = protowire.AppendFixed32(b, p.From)
	}
	b = protowire.AppendTag(b, 2, protowire.Fixed32Type)
	b = protowire.AppendFixed32(b, p.To)
	if p.Channel != 0 {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(p.Channel))
	}
	b = protowire.AppendTag(b, 4, protowire.BytesType)
	b = protowire.AppendBytes(b, data)
	b = protowire.AppendTag(b, 6, protowire.Fixed32Type)
	b = protowire.AppendFixed32(b, p.ID)
	if p.RxTime != 0 {
		b = protowire.AppendTag(b, 7, protowire.Fixed32Type)
		b = protowire.AppendFixed32(b, p.RxTime)
	}
	if p.HopLimit != 0 {
		b = protowire.AppendTag(b, 9, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(p.HopLimit))
	}
	for _, f := range []struct {
		num protowire.Number
		v   bool
	}{{10, p.WantAck}, {14, p.ViaMQTT}} {
		if f.v {
			b = protowire.AppendTag(b, f.num, protowire.VarintType)
			b = protowire.AppendVarint(b, 1)
		}
	}
	if len(p.PublicKey) > 0 {
		b = protowire.AppendTag(b, 16, protowire.BytesType)
		b = protowire.AppendBytes(b, p.PublicKey)
	}
	if p.PKIEncrypted {
		b = protowire.AppendTag(b, 17, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
	}
	return b
}

func (m toRadio) encode() []byte {
	var b []byte
	switch {
	case m.Packet != nil:
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendBytes(b, m.Packet.encode())
	case m.Disconnect:
		b = protowire.AppendTag(b, 4, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
	case m.Heartbeat:
		b = protowire.AppendTag(b, 7, protowire.BytesType)
		b = protowire.AppendBytes(b, nil)
	default:
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(m.WantConfigID))
	}
	return b
}

// fields calls fn for each field of b; fn returns the bytes it consumed, or
// -1 to skip the field.
func fields(b []byte, fn func(num protowire.Number, typ protowire.Type, b []byte) int) error {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return errMeshProto
		}
		b = b[n:]
		n = fn(num, typ, b)
		if n == -1 {
			n = protowire.ConsumeFieldValue(num, typ, b)
		}
		if n < 0 {
			return errMeshProto
		}
		b = b[n:]
	}
	return nil
}

// varint reads a varint field of type typ, -1 if the type does not match.
func varint(typ protowire.Type, b []byte, v *uint64) int {
	if typ != protowire.VarintType {
		return -1
	}
	x, n := protowire.ConsumeVarint(b)
	*v = x
	return n
}

func fixed32(typ protowire.Type, b []byte, v *uint32) int {
	if typ != protowire.Fixed32Type {
		return -1
	}
	x, n := protowire.ConsumeFixed32(b)
	*v = x
	return n
}

func message(typ protowire.Type, b []byte, v *[]byte) int {
	if typ != protowire.BytesType {
		return -1
	}
	x, n := protowire.ConsumeBytes(b)
	*v = x
	return n
}

func decodePacket(b []byte) (meshPacket, error) {
	var p meshPacket
	var data []byte
	err := fields(b, func(num protowire.Number, typ protowire.Type, b []byte) int {
		var x uint64
		switch num {
		case 1:
			return fixed32(typ, b, &p.From)
		case 2:
			return fixed32(typ, b, &p.To)
		case 3:
			n := varint(typ, b, &x)
			p.Channel = uint32(x)
			return n
		case 4:
			return message(typ, b, &data)
		case 6:
			return fixed32(typ, b, &p.ID)
		case 7:
			return fixed32(typ, b, &p.RxTime)
		case 9:
			n := varint(typ, b, &x)
			p.HopLimit = uint32(x)
			return n
		case 10:
			n := varint(typ, b, &x)
			p.WantAck = x != 0
			return n
		case 14:
			n := varint(typ, b, &x)
			p.ViaMQTT = x != 0
			return n
		case 16:
			return message(typ, b, &p.PublicKey)
		case 17:
			n := varint(typ, b, &x)
			p.PKIEncrypted = x != 0
			return n
		}
		return -1
	})
	if err != nil {
		return p, err
	}
	err = fields(data, func(num protowire.Number, typ protowire.Type, b []byte) int {
		var x uint64
		switch num {
		case 1:
			n := varint(typ, b, &x)
			p.Portnum = uint32(x)
			return n
		case 2:
			return message(typ, b, &p.Payload)
		case 6:
			return fixed32(typ, b, &p.RequestID)
		case 7:
			return fixed32(typ, b, &p.ReplyID)
		case 8:
			return fixed32(typ, b, &p.Emoji)
		}
		return -1
	})
	return p, err
}

// encodeRoutingError is the payload of a ROUTING_APP packet: a Routing
// message with its error_reason.
func encodeRoutingError(code int32) []byte {
	b := protowire.AppendTag(nil, 3, protowire.VarintType)
	return protowire.AppendVarint(b, uint64(int64(code)))
}

// routingError returns the error_reason of a ROUTING_APP packet; ok is
// false for another packet, or for an ack without error.
func routingError(p meshPacket) (code int32, ok bool) {
	if p.Portnum != meshRoutingPort {
		return 0, false
	}
	fields(p.Payload, func(num protowire.Number, typ protowire.Type, b []byte) int {
		if num != 3 {
			return -1
		}
		var x uint64
		n := varint(typ, b, &x)
		code = int32(x)
		return n
	})
	return code, code != 0
}

func (i meshNodeInfo) encode() []byte {
	var user []byte
	user = protowire.AppendTag(user, 2, protowire.BytesType)
	user = protowire.AppendString(user, i.LongName)
	user = protowire.AppendTag(user, 3, protowire.BytesType)
	user = protowire.AppendString(user, i.ShortName)
	if len(i.PublicKey) > 0 {
		user = protowire.AppendTag(user, 8, protowire.BytesType)
		user = protowire.AppendBytes(user, i.PublicKey)
	}
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(i.Num))
	if i.LongName != "" || i.ShortName != "" || len(i.PublicKey) > 0 {
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		b = protowire.AppendBytes(b, user)
	}
	return b
}

func decodeNodeInfo(b []byte) (meshNodeInfo, error) {
	var (
		i    meshNodeInfo
		user []byte
	)
	err := fields(b, func(num protowire.Number, typ protowire.Type, b []byte) int {
		switch num {
		case 1:
			var x uint64
			n := varint(typ, b, &x)
			i.Num = uint32(x)
			return n
		case 2:
			return message(typ, b, &user)
		}
		return -1
	})
	if err != nil {
		return i, err
	}
	err = fields(user, func(num protowire.Number, typ protowire.Type, b []byte) int {
		var v []byte
		switch num {
		case 2:
			n := message(typ, b, &v)
			i.LongName = string(v)
			return n
		case 3:
			n := message(typ, b, &v)
			i.ShortName = string(v)
			return n
		case 8:
			return message(typ, b, &i.PublicKey)
		}
		return -1
	})
	return i, err
}

func decodeToRadio(b []byte) (toRadio, error) {
	var m toRadio
	err := fields(b, func(num protowire.Number, typ protowire.Type, b []byte) int {
		var x uint64
		switch num {
		case 1:
			var data []byte
			n := message(typ, b, &data)
			if n >= 0 {
				p, err := decodePacket(data)
				if err != nil {
					return -2
				}
				m.Packet = &p
			}
			return n
		case 3:
			n := varint(typ, b, &x)
			m.WantConfigID = uint32(x)
			return n
		case 4:
			n := varint(typ, b, &x)
			m.Disconnect = x != 0
			return n
		case 7:
			var data []byte
			n := message(typ, b, &data)
			m.Heartbeat = n >= 0
			return n
		}
		return -1
	})
	return m, err
}

func (c meshChannelInfo) encode() []byte {
	var settings []byte
	if len(c.psk) > 0 {
		settings = protowire.AppendTag(settings, 2, protowire.BytesType)
		settings = protowire.AppendBytes(settings, c.psk)
	}
	if c.Name != "" {
		settings = protowire.AppendTag(settings, 3, protowire.BytesType)
		settings = protowire.AppendString(settings, c.Name)
	}
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(c.Index))
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendBytes(b, settings)
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(c.Role))
	return b
}

func decodeChannel(b []byte) (meshChannelInfo, error) {
	var c meshChannelInfo
	var settings []byte
	err := fields(b, func(num protowire.Number, typ protowire.Type, b []byte) int {
		var x uint64
		switch num {
		case 1:
			n := varint(typ, b, &x)
			c.Index = int(int32(x))
			return n
		case 2:
			return message(typ, b, &settings)
		case 3:
			n := varint(typ, b, &x)
			c.Role = int(x)
			return n
		}
		return -1
	})
	if err != nil {
		return c, err
	}
	err = fields(settings, func(num protowire.Number, typ protowire.Type, b []byte) int {
		if num != 3 {
			return -1 // the key (2) is skipped, never kept
		}
		var name []byte
		n := message(typ, b, &name)
		c.Name = string(name)
		return n
	})
	return c, err
}

// encode writes one FromRadio message: the first field set of m.
func (m fromRadio) encode() []byte {
	var b []byte
	switch {
	case m.HasMyInfo:
		var info []byte
		info = protowire.AppendTag(info, 1, protowire.VarintType)
		info = protowire.AppendVarint(info, uint64(m.MyNodeNum))
		b = protowire.AppendTag(b, 3, protowire.BytesType)
		b = protowire.AppendBytes(b, info)
	case m.Channel != nil:
		b = protowire.AppendTag(b, 10, protowire.BytesType)
		b = protowire.AppendBytes(b, m.Channel.encode())
	case m.HasComplete:
		b = protowire.AppendTag(b, 7, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(m.ConfigCompleteID))
	case m.Rebooted:
		b = protowire.AppendTag(b, 8, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
	case m.Packet != nil:
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		b = protowire.AppendBytes(b, m.Packet.encode())
	case m.NodeInfo != nil:
		b = protowire.AppendTag(b, 4, protowire.BytesType)
		b = protowire.AppendBytes(b, m.NodeInfo.encode())
	case m.Queue != nil:
		var q []byte
		q = protowire.AppendTag(q, 1, protowire.VarintType)
		q = protowire.AppendVarint(q, uint64(int64(m.Queue.Res)))
		q = protowire.AppendTag(q, 2, protowire.VarintType)
		q = protowire.AppendVarint(q, uint64(m.Queue.Free))
		q = protowire.AppendTag(q, 3, protowire.VarintType)
		q = protowire.AppendVarint(q, uint64(m.Queue.MaxLen))
		q = protowire.AppendTag(q, 4, protowire.VarintType)
		q = protowire.AppendVarint(q, uint64(m.Queue.PacketID))
		b = protowire.AppendTag(b, 11, protowire.BytesType)
		b = protowire.AppendBytes(b, q)
	case m.Preset >= 0:
		var lora []byte
		lora = protowire.AppendTag(lora, 1, protowire.VarintType)
		lora = protowire.AppendVarint(lora, 1)
		lora = protowire.AppendTag(lora, 2, protowire.VarintType)
		lora = protowire.AppendVarint(lora, uint64(m.Preset))
		var config []byte
		config = protowire.AppendTag(config, 6, protowire.BytesType)
		config = protowire.AppendBytes(config, lora)
		b = protowire.AppendTag(b, 5, protowire.BytesType)
		b = protowire.AppendBytes(b, config)
	}
	return b
}

func decodeFromRadio(b []byte) (fromRadio, error) {
	m := fromRadio{Preset: -1}
	var inner error
	err := fields(b, func(num protowire.Number, typ protowire.Type, b []byte) int {
		var (
			x    uint64
			data []byte
		)
		switch num {
		case 2: // packet
			n := message(typ, b, &data)
			if n >= 0 {
				p, err := decodePacket(data)
				m.Packet, inner = &p, err
			}
			return n
		case 4: // node_info
			n := message(typ, b, &data)
			if n >= 0 {
				i, err := decodeNodeInfo(data)
				m.NodeInfo, inner = &i, err
			}
			return n
		case 3: // my_info
			n := message(typ, b, &data)
			if n >= 0 {
				m.HasMyInfo = true
				inner = fields(data, func(num protowire.Number, typ protowire.Type, b []byte) int {
					if num != 1 {
						return -1
					}
					n := varint(typ, b, &x)
					m.MyNodeNum = uint32(x)
					return n
				})
			}
			return n
		case 5: // config: only lora.modem_preset
			n := message(typ, b, &data)
			if n >= 0 {
				inner = fields(data, func(num protowire.Number, typ protowire.Type, b []byte) int {
					if num != 6 {
						return -1
					}
					var lora []byte
					n := message(typ, b, &lora)
					if n >= 0 {
						m.Preset = 0
						inner = fields(lora, func(num protowire.Number, typ protowire.Type, b []byte) int {
							if num != 2 {
								return -1
							}
							n := varint(typ, b, &x)
							m.Preset = int32(x)
							return n
						})
					}
					return n
				})
			}
			return n
		case 7:
			n := varint(typ, b, &x)
			m.ConfigCompleteID, m.HasComplete = uint32(x), n >= 0
			return n
		case 8:
			n := varint(typ, b, &x)
			m.Rebooted = n >= 0 && x != 0
			return n
		case 10:
			n := message(typ, b, &data)
			if n >= 0 {
				c, err := decodeChannel(data)
				m.Channel, inner = &c, err
			}
			return n
		case 11:
			n := message(typ, b, &data)
			if n >= 0 {
				q := &queueStatus{}
				inner = fields(data, func(num protowire.Number, typ protowire.Type, b []byte) int {
					var n int
					switch num {
					case 1:
						n = varint(typ, b, &x)
						q.Res = int32(x)
					case 2:
						n = varint(typ, b, &x)
						q.Free = uint32(x)
					case 3:
						n = varint(typ, b, &x)
						q.MaxLen = uint32(x)
					case 4:
						n = varint(typ, b, &x)
						q.PacketID = uint32(x)
					default:
						return -1
					}
					return n
				})
				m.Queue = q
			}
			return n
		}
		return -1
	})
	if err == nil {
		err = inner
	}
	if err != nil {
		return m, fmt.Errorf("%w : %v", errMeshProto, err)
	}
	return m, nil
}

// meshPresets names the LoRa modem presets, shown for a primary channel
// without a name.
var meshPresets = map[int32]string{
	0: "LongFast", 1: "LongSlow", 2: "VeryLongSlow", 3: "MediumSlow", 4: "MediumFast",
	5: "ShortSlow", 6: "ShortFast", 7: "LongModerate", 8: "ShortTurbo",
}

func meshPresetName(p int32) string {
	if name, ok := meshPresets[p]; ok {
		return name
	}
	return "LongFast"
}
