package main

import (
	"bytes"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestMeshProtoRoundTrip(t *testing.T) {
	p := meshPacket{To: meshBroadcast, Channel: 2, ID: 0xdeadbeef, HopLimit: meshHopLimit,
		Portnum: meshTextPort, Payload: []byte("Paul : bonjour")}
	m, err := decodeToRadio(toRadio{Packet: &p}.encode())
	if err != nil || m.Packet == nil {
		t.Fatalf("decode: %v %+v", err, m)
	}
	got := *m.Packet
	if got.To != p.To || got.Channel != 2 || got.ID != p.ID || got.HopLimit != 3 || got.Portnum != 1 ||
		!bytes.Equal(got.Payload, p.Payload) {
		t.Fatalf("got %+v", got)
	}
	if m, _ := decodeToRadio(toRadio{WantConfigID: 42}.encode()); m.WantConfigID != 42 || m.Packet != nil {
		t.Fatalf("want_config: %+v", m)
	}
	if m, _ := decodeToRadio(toRadio{Disconnect: true}.encode()); !m.Disconnect {
		t.Fatal("disconnect")
	}

	for _, in := range []fromRadio{
		{HasMyInfo: true, MyNodeNum: 7, Preset: -1},
		{Channel: &meshChannelInfo{Index: 1, Name: "famille", Role: meshRoleSecondary, psk: []byte("secret")}, Preset: -1},
		{HasComplete: true, ConfigCompleteID: 99, Preset: -1},
		{Rebooted: true, Preset: -1},
		{Queue: &queueStatus{Res: 0, Free: 15, MaxLen: 16, PacketID: 12}, Preset: -1},
		{Preset: 4},
	} {
		out, err := decodeFromRadio(in.encode())
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		switch {
		case in.HasMyInfo:
			if out.MyNodeNum != 7 {
				t.Fatalf("my_info %+v", out)
			}
		case in.Channel != nil:
			c := out.Channel
			if c == nil || c.Index != 1 || c.Name != "famille" || c.Role != 2 || c.psk != nil {
				t.Fatalf("channel %+v", c)
			}
		case in.HasComplete:
			if !out.HasComplete || out.ConfigCompleteID != 99 {
				t.Fatalf("complete %+v", out)
			}
		case in.Rebooted:
			if !out.Rebooted {
				t.Fatal("rebooted")
			}
		case in.Queue != nil:
			if *out.Queue != *in.Queue {
				t.Fatalf("queue %+v", out.Queue)
			}
		default:
			if out.Preset != 4 || meshPresetName(out.Preset) != "MediumFast" {
				t.Fatalf("preset %+v", out)
			}
		}
	}
}

func TestMeshProtoUnknownFields(t *testing.T) {
	// An unknown field (99, string) before the queue status is skipped.
	b := protowire.AppendTag(nil, 99, protowire.BytesType)
	b = protowire.AppendString(b, "futur")
	b = append(b, fromRadio{Queue: &queueStatus{Res: 3, PacketID: 5}, Preset: -1}.encode()...)
	m, err := decodeFromRadio(b)
	if err != nil || m.Queue == nil || m.Queue.Res != 3 || m.Queue.PacketID != 5 {
		t.Fatalf("%v %+v", err, m)
	}
	if _, err := decodeFromRadio([]byte{0x5a, 0x10, 0x01}); err == nil {
		t.Fatal("truncated message accepted")
	}
}

// 027: the fields of a direct message, a reaction, the node list and the
// heartbeat (research.md R1).
func TestMeshProtoDirect(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	p := meshPacket{From: 0x0000000a, To: 0x0000000b, ID: 77, HopLimit: meshHopLimit, Portnum: meshTextPort,
		Payload: []byte("⏳"), WantAck: true, RxTime: 1799999999, ViaMQTT: true, PublicKey: key, PKIEncrypted: true,
		RequestID: 5, ReplyID: 66, Emoji: 1}
	m, err := decodeToRadio(toRadio{Packet: &p}.encode())
	if err != nil || m.Packet == nil {
		t.Fatalf("decode: %v %+v", err, m)
	}
	got := *m.Packet
	if got.From != p.From || got.To != p.To || !got.WantAck || got.RxTime != p.RxTime || !got.ViaMQTT ||
		!bytes.Equal(got.PublicKey, key) || !got.PKIEncrypted || got.RequestID != 5 || got.ReplyID != 66 ||
		got.Emoji != 1 || string(got.Payload) != "⏳" {
		t.Fatalf("got %+v", got)
	}
	// A channel packet keeps the 025 encoding: no new field written.
	plain := meshPacket{To: meshBroadcast, ID: 1, Portnum: meshTextPort, Payload: []byte("x")}
	if m, _ := decodeToRadio(toRadio{Packet: &plain}.encode()); m.Packet.WantAck || m.Packet.PKIEncrypted ||
		m.Packet.PublicKey != nil || m.Packet.ReplyID != 0 || m.Packet.Emoji != 0 || m.Packet.From != 0 {
		t.Fatalf("canal : %+v", m.Packet)
	}
	if m, err := decodeToRadio(toRadio{Heartbeat: true}.encode()); err != nil || !m.Heartbeat || m.WantConfigID != 0 {
		t.Fatalf("heartbeat : %v %+v", err, m)
	}

	in := fromRadio{Packet: &p, Preset: -1}
	out, err := decodeFromRadio(in.encode())
	if err != nil || out.Packet == nil || out.Packet.From != p.From || out.Packet.ReplyID != 66 ||
		!bytes.Equal(out.Packet.PublicKey, key) {
		t.Fatalf("packet : %v %+v", err, out.Packet)
	}
	info := meshNodeInfo{Num: 0x0000000b, LongName: "Poche", ShortName: "0b00", PublicKey: key}
	out, err = decodeFromRadio(fromRadio{NodeInfo: &info, Preset: -1}.encode())
	if err != nil || out.NodeInfo == nil || out.NodeInfo.Num != 0x0b || out.NodeInfo.LongName != "Poche" ||
		out.NodeInfo.ShortName != "0b00" || !bytes.Equal(out.NodeInfo.PublicKey, key) {
		t.Fatalf("node_info : %v %+v", err, out.NodeInfo)
	}
	// An old firmware: no key, no user.
	out, _ = decodeFromRadio(fromRadio{NodeInfo: &meshNodeInfo{Num: 12}, Preset: -1}.encode())
	if out.NodeInfo == nil || out.NodeInfo.Num != 12 || out.NodeInfo.PublicKey != nil {
		t.Fatalf("sans clé : %+v", out.NodeInfo)
	}

	// ROUTING_APP: the error of a packet sent, read from Routing.error_reason.
	nak := meshPacket{From: 0x0a, To: 0x0a, Portnum: meshRoutingPort, RequestID: 77,
		Payload: encodeRoutingError(meshPKISendFailPublicKey)}
	out, _ = decodeFromRadio(fromRadio{Packet: &nak, Preset: -1}.encode())
	if code, ok := routingError(*out.Packet); !ok || code != meshPKISendFailPublicKey || out.Packet.RequestID != 77 {
		t.Fatalf("routing : %d %v %+v", code, ok, out.Packet)
	}
	if _, ok := routingError(meshPacket{Portnum: meshRoutingPort, Payload: encodeRoutingError(0)}); ok {
		t.Fatal("accusé sans erreur pris pour une erreur")
	}
	if _, ok := routingError(p); ok {
		t.Fatal("texte pris pour un accusé")
	}
}

// Unknown fields of the new messages are skipped too.
func TestMeshProtoDirectUnknownFields(t *testing.T) {
	var user []byte
	user = protowire.AppendTag(user, 1, protowire.BytesType)
	user = protowire.AppendString(user, "!0000000b")
	user = protowire.AppendTag(user, 2, protowire.BytesType)
	user = protowire.AppendString(user, "Poche")
	user = protowire.AppendTag(user, 5, protowire.VarintType)
	user = protowire.AppendVarint(user, 43)
	var info []byte
	info = protowire.AppendTag(info, 1, protowire.VarintType)
	info = protowire.AppendVarint(info, 11)
	info = protowire.AppendTag(info, 2, protowire.BytesType)
	info = protowire.AppendBytes(info, user)
	info = protowire.AppendTag(info, 4, protowire.Fixed32Type)
	info = protowire.AppendFixed32(info, 1234)
	b := protowire.AppendTag(nil, 4, protowire.BytesType)
	b = protowire.AppendBytes(b, info)
	m, err := decodeFromRadio(b)
	if err != nil || m.NodeInfo == nil || m.NodeInfo.Num != 11 || m.NodeInfo.LongName != "Poche" {
		t.Fatalf("%v %+v", err, m.NodeInfo)
	}

	var pkt []byte
	pkt = protowire.AppendTag(pkt, 8, protowire.Fixed32Type) // rx_snr
	pkt = protowire.AppendFixed32(pkt, 0)
	pkt = protowire.AppendTag(pkt, 1, protowire.Fixed32Type)
	pkt = protowire.AppendFixed32(pkt, 0x0b)
	pkt = protowire.AppendTag(pkt, 15, protowire.VarintType) // hop_start
	pkt = protowire.AppendVarint(pkt, 3)
	b = protowire.AppendTag(nil, 2, protowire.BytesType)
	b = protowire.AppendBytes(b, pkt)
	if m, err := decodeFromRadio(b); err != nil || m.Packet == nil || m.Packet.From != 0x0b {
		t.Fatalf("%v %+v", err, m.Packet)
	}
}
