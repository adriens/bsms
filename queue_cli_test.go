package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// 027 T026: an SMS born from the mesh shows its origin in bsms queue
// (FR-008).
func TestQueueMeshOrigin(t *testing.T) {
	e, st := meshReplyEnv(t)
	sent := forwarded(t, e, st, "+687000001", "Tu es bien arrivé ?", 0x0b)
	if err := st.meshReceive(0x0a, dmFrom(900, sent[0], "Oui")); err != nil {
		t.Fatal(err)
	}
	if _, _, code := e.run(&fakePhone{}, nil, "send", "--queue", "--no-poll", "+687000003", "Rien à voir"); code != 0 {
		t.Fatal(code)
	}
	rx := rxRows(t, st)[0]
	run := func(args ...string) string {
		t.Helper()
		out, errOut, code := e.run(&fakePhone{}, nil, append([]string{"queue"}, args...)...)
		if code != 0 {
			t.Fatalf("%v : %d %q", args, code, errOut)
		}
		return out
	}
	line := func(out, text string) string {
		t.Helper()
		for l := range strings.SplitSeq(out, "\n") {
			if strings.Contains(l, text) {
				return l
			}
		}
		t.Fatalf("%q sans %q", out, text)
		return ""
	}

	out := run("list")
	if !strings.Contains(line(out, "Oui"), "mesh !0000000b") || strings.Contains(line(out, "Rien à voir"), "mesh") {
		t.Fatalf("%q", out)
	}
	var doc struct {
		SMS []map[string]any
	}
	if err := json.Unmarshal([]byte(run("--json", "list")), &doc); err != nil || len(doc.SMS) != 2 {
		t.Fatal(err, doc)
	}
	for _, m := range doc.SMS {
		mesh := m["text"] == "Oui"
		if mesh && (m["mesh_rx_id"] != float64(rx.ID) || m["mesh_node"] != "!0000000b") {
			t.Fatalf("%v", m)
		}
		if _, ok := m["mesh_rx_id"]; !mesh && ok {
			t.Fatalf("%v", m)
		}
	}

	st.db.Exec(`UPDATE sms SET state = 'sent', finished_at = ? WHERE id = ?`, ts(st.now()), rx.SMS.Int64)
	if out = run("history"); !strings.Contains(line(out, "Oui"), "mesh !0000000b") {
		t.Fatalf("%q", out)
	}
	if out = run("--json", "history"); !strings.Contains(out, `"mesh_node":"!0000000b"`) {
		t.Fatalf("%q", out)
	}
}
