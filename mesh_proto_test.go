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
