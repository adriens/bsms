package main

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"
)

func TestMeshAPI(t *testing.T) {
	shortMeshDelays(t)
	at := newAPITest(t)
	st := at.st
	n, addr := startSimNode(t)
	putSetting(st.db, meshNodeS, addr)
	putSetting(st.db, meshEnabledS, "true")
	putSetting(st.db, meshSinceS, ts(st.now()))
	st.setMeshRight("@famille", "famille", true)
	st.setMeshRight("zoe", "bsms-prive", true)
	replaceChannels(t, st, "famille")
	_, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		_, err := enqueueMesh(tx, "send", 0, "famille", []string{"1/2 secret un", "2/2 secret deux"}, st.now(), defaultMeshTTL)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	code, doc, _ := at.do("GET", "/mesh", nil)
	node, _ := doc["node"].(map[string]any)
	queue, _ := doc["queue"].(map[string]any)
	if code != 200 || doc["enabled"] != true || doc["since"] == nil || node["link"] != "tcp" || node["local"] != true ||
		node["reachable"] != true || queue["pending"] != 2.0 || queue["rate"] != 20.0 || doc["rights"] != 2.0 {
		t.Fatalf("/mesh : %d %v", code, doc)
	}

	code, doc, _ = at.do("GET", "/mesh/channels", nil)
	chans, _ := doc["channels"].([]any)
	if code != 200 || len(chans) != 2 || chans[0].(map[string]any)["display"] != "LongFast" {
		t.Fatalf("/mesh/channels : %d %v", code, doc)
	}

	code, doc, w := at.do("GET", "/mesh/rights", nil)
	body := w.Body.String()
	if code != 200 || !strings.Contains(body, `{"kind":"group","name":"famille","channels":["famille"]}`) ||
		!strings.Contains(body, `{"channel":"famille","via":"famille"}`) ||
		!strings.Contains(body, `{"channel":"bsms-prive","via":null}`) ||
		!strings.Contains(body, `"unknown_channels":["bsms-prive"]`) || strings.Contains(body, "+687") {
		t.Fatalf("/mesh/rights : %d %s", code, body)
	}

	code, doc, w = at.do("GET", "/mesh/messages?state=pending&limit=1", nil)
	msgs, _ := doc["messages"].([]any)
	if code != 200 || len(msgs) != 1 || msgs[0].(map[string]any)["part"] != 2.0 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("/mesh/messages : %d %s", code, w.Body.String())
	}
	for _, q := range []string{"limit=501", "limit=0", "state=perdu"} {
		if code, _, _ = at.do("GET", "/mesh/messages?"+q, nil); code != 400 {
			t.Fatalf("%s : %d", q, code)
		}
	}
	for _, path := range []string{"/mesh", "/mesh/channels", "/mesh/rights", "/mesh/messages"} {
		if code, _, _ = at.do("GET", path, nil, func(r *http.Request) { r.SetBasicAuth("bsms", "faux") }); code != 401 {
			t.Fatalf("%s sans authentification : %d", path, code)
		}
		if code, _, _ = at.do("POST", path, "{}"); code != http.StatusMethodNotAllowed {
			t.Fatalf("POST %s : %d", path, code)
		}
	}
	if sessions, _ := n.counts(); sessions != 0 {
		t.Fatal("l'API a ouvert une session avec le nœud :", sessions)
	}
	if s := meshStates(t, st); s["pending"] != 2 {
		t.Fatal("l'API a touché la file", s)
	}
}

// 027 T025: the replies, trusted nodes and acks, read only and without
// text nor contact (contracts/api.md).
func TestMeshRepliesAPI(t *testing.T) {
	e, st := meshReplyEnv(t)
	at := &apiTest{t: t, e: e, st: st, api: &apiServer{st: st, user: "bsms", password: "motdepasse-de-test", port: 8080}}
	sent := forwarded(t, e, st, "+687000001", "Tu es bien arrivé ?", 0x0b)
	for i, text := range []string{"Oui secret", "   "} {
		if err := st.meshReceive(0x0a, dmFrom(uint32(700+i), sent[0], text)); err != nil {
			t.Fatal(err)
		}
	}
	rows := rxRows(t, st)
	st.db.Exec(`UPDATE sms SET state = 'sent' WHERE id = ?`, rows[0].SMS.Int64)

	code, doc, _ := at.do("GET", "/mesh", nil)
	replies, _ := doc["replies"].(map[string]any)
	queue, _ := doc["queue"].(map[string]any)
	if code != 200 || replies["enabled"] != true || replies["cause"] != nil || replies["window"] != "24h" ||
		replies["rate"] != 10.0 || replies["daily"] != 20.0 || replies["last_hour"] != 1.0 || replies["last_day"] != 1.0 ||
		doc["link"] != "on_demand" || doc["trusted"] != 1.0 || queue["acks_pending"] != 2.0 {
		t.Fatalf("/mesh : %d %v", code, doc)
	}

	code, doc, w := at.do("GET", "/mesh/trusted", nil)
	list, _ := doc["trusted"].([]any)
	if code != 200 || len(list) != 1 {
		t.Fatalf("/mesh/trusted : %d %s", code, w.Body.String())
	}
	if n := list[0].(map[string]any); n["node"] != "!0000000b" || n["name"] != "Poche" ||
		n["public_key"] != meshFingerprint(simKey(0x0b)) || n["key_prefix"] != meshKeyPrefix(simKey(0x0b)) ||
		n["key_changed"] != false || n["created_at"] == nil {
		t.Fatalf("/mesh/trusted : %v", n)
	}

	code, doc, w = at.do("GET", "/mesh/replies", nil)
	list, _ = doc["replies"].([]any)
	if code != 200 || len(list) != 2 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "687") {
		t.Fatalf("/mesh/replies : %d %s", code, w.Body.String())
	}
	r := list[1].(map[string]any)
	if r["id"] != float64(rows[0].ID) || r["node"] != "!0000000b" || r["packet_id"] != 700.0 || r["pki"] != true ||
		r["reply_id"] != float64(sent[0]) || r["result"] != "queued" || r["cause"] != nil || r["sms_id"] != float64(rows[0].SMS.Int64) ||
		r["sms_state"] != "sent" || r["ack"] != "waiting" || r["inbox_id"] == nil || r["batch"] == nil || r["received_at"] == nil {
		t.Fatalf("/mesh/replies : %v", r)
	}
	code, doc, _ = at.do("GET", "/mesh/replies?result=refused&limit=1", nil)
	list, _ = doc["replies"].([]any)
	if code != 200 || len(list) != 1 || list[0].(map[string]any)["cause"] != "texte vide" || list[0].(map[string]any)["sms_id"] != nil {
		t.Fatalf("/mesh/replies?result=refused : %d %v", code, doc)
	}
	for _, q := range []string{"limit=501", "limit=0", "result=perdu"} {
		if code, _, _ = at.do("GET", "/mesh/replies?"+q, nil); code != 400 {
			t.Fatalf("%s : %d", q, code)
		}
	}

	code, doc, w = at.do("GET", "/mesh/messages", nil)
	if code != 200 || !strings.Contains(w.Body.String(), `"origin":"ack","inbox_id":null,"channel":"direct"`) ||
		!strings.Contains(w.Body.String(), `"dest":"!0000000b","reply_to":700,"emoji":true`) ||
		!strings.Contains(w.Body.String(), `"dest":"!0000000b","reply_to":null,"emoji":false`) {
		t.Fatalf("/mesh/messages : %d %s", code, w.Body.String())
	}

	receive(t, e, st, "+687000001", "mesh:stop", 0)
	code, doc, w = at.do("GET", "/mesh", nil)
	replies, _ = doc["replies"].(map[string]any)
	if code != 200 || replies["enabled"] != false || replies["cause"] != "stop" || replies["at"] == nil ||
		strings.Contains(strings.ToLower(w.Body.String()), "jeanne") {
		t.Fatalf("/mesh après mesh:stop : %d %s", code, w.Body.String())
	}

	for _, path := range []string{"/mesh/trusted", "/mesh/replies"} {
		if code, _, _ = at.do("GET", path, nil, func(r *http.Request) { r.SetBasicAuth("bsms", "faux") }); code != 401 {
			t.Fatalf("%s sans authentification : %d", path, code)
		}
		for _, m := range []string{"POST", "PUT", "DELETE"} {
			if code, _, _ = at.do(m, path, "{}"); code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s : %d", m, path, code)
			}
		}
	}
}
