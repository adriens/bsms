package main

import (
	"database/sql"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// The mesh routes only read the database: none opens a session with the
// node, none writes (contracts/api.md, #86 for writing).

var meshMessageStates = []string{"pending", "sending", "sent", "unknown", "expired", "refused", "cancelled"}

func (s *apiServer) getMesh(w http.ResponseWriter, _ *http.Request) {
	cfg, err := loadMeshConfig(s.st.db)
	if err != nil {
		writeError(w, err)
		return
	}
	counts, err := s.st.meshCounts()
	if err != nil {
		writeError(w, err)
		return
	}
	rights, err := s.st.meshRightsCount()
	if err != nil {
		writeError(w, err)
		return
	}
	type nodeDoc struct {
		Link      *string  `json:"link"`
		Address   *string  `json:"address"`
		Local     *bool    `json:"local"`
		LastSeen  *instant `json:"last_seen"`
		Reachable *bool    `json:"reachable"`
	}
	var node nodeDoc
	switch {
	case s.st.demo:
		link, addr, local := "simulated", "démo", true
		node.Link, node.Address, node.Local = &link, &addr, &local
	case cfg.Node != "":
		if m, err := parseMeshNode(cfg.Node); err == nil {
			link, addr, local := "tcp", m.String(), meshLocal(m)
			if m.Serial {
				link = "serial"
			}
			node.Link, node.Address, node.Local = &link, &addr, &local
		}
	}
	var seen sql.NullString
	if err := s.st.db.QueryRow(`SELECT max(seen_at) FROM mesh_channel`).Scan(&seen); err != nil {
		writeError(w, err)
		return
	}
	if t, err := parseTS(seen.String); seen.Valid && err == nil {
		node.LastSeen = &t
		ok := true
		node.Reachable = &ok
	}
	if last, err := lastMeshEvent(s.st.db, "mesh_node_lost", "mesh_node_back"); err != nil {
		writeError(w, err)
		return
	} else if last != "" {
		ok := last == "mesh_node_back"
		node.Reachable = &ok
	}
	var resume *instant
	if counts.SentHour >= cfg.Rate {
		var oldest sql.NullString
		if err := s.st.db.QueryRow(`SELECT min(sent_at) FROM mesh_message WHERE state = 'sent' AND sent_at > ?
			AND origin IN ('send', 'sms')`,
			ts(s.st.now().Add(-time.Hour))).Scan(&oldest); err != nil {
			writeError(w, err)
			return
		}
		if t, err := parseTS(oldest.String); oldest.Valid && err == nil {
			resume = &instant{t.Add(time.Hour)}
		}
	}
	replies, err := s.st.meshRepliesInfo(cfg)
	if err != nil {
		writeError(w, err)
		return
	}
	var trusted, acks int
	if s.st.schema >= meshReplySchema {
		if err := s.st.db.QueryRow(`SELECT (SELECT count(*) FROM mesh_trust),
			(SELECT count(*) FROM mesh_message WHERE origin = 'ack' AND state IN ('pending', 'sending'))`).
			Scan(&trusted, &acks); err != nil {
			writeError(w, err)
			return
		}
	}
	doc := map[string]any{"enabled": cfg.active(s.st.now()), "since": nil, "until": nil, "node": node,
		"queue": map[string]any{"pending": counts.Pending, "unknown": counts.Unknown, "expired_24h": counts.Expired,
			"sent_last_hour": counts.SentHour, "rate": cfg.Rate, "resume_at": resume, "acks_pending": acks},
		"rights": rights, "replies": replies.json(), "link": s.st.meshLinkMode(), "trusted": trusted}
	if cfg.Enabled && !cfg.Since.IsZero() {
		doc["since"] = instant{cfg.Since}
	}
	if !cfg.Until.IsZero() {
		doc["until"] = instant{cfg.Until}
	}
	if s.simulation {
		doc["simulation"] = true
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *apiServer) getMeshChannels(w http.ResponseWriter, _ *http.Request) {
	list, err := s.st.meshChannels()
	if err != nil {
		writeError(w, err)
		return
	}
	type channelDoc struct {
		Index   int     `json:"index"`
		Key     string  `json:"key"`
		Name    string  `json:"name"`
		Display string  `json:"display"`
		Role    string  `json:"role"`
		SeenAt  instant `json:"seen_at"`
	}
	out := make([]channelDoc, len(list))
	for i, c := range list {
		out[i] = channelDoc{c.Index, c.Key, c.Name, c.Name, c.Role, c.SeenAt}
		if c.Name == "" {
			out[i].Display = c.Key
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": out})
}

func (s *apiServer) getMeshRights(w http.ResponseWriter, _ *http.Request) {
	list, err := s.st.meshRights()
	if err != nil {
		writeError(w, err)
		return
	}
	type channelDoc struct {
		Channel string  `json:"channel"`
		Via     *string `json:"via"`
	}
	type rightDoc struct {
		Kind     string `json:"kind"`
		Name     string `json:"name"`
		Channels any    `json:"channels"`
	}
	var (
		out     []rightDoc
		groups  = map[string][]string{}
		members = map[string][]channelDoc{}
		order   []string
		unknown = []string{}
	)
	for _, r := range list {
		name := r.Target
		if r.Kind == "group" {
			name = name[1:]
		}
		id := r.Kind + " " + name
		if _, ok := groups[id]; !ok {
			if _, ok := members[id]; !ok {
				order = append(order, id)
			}
		}
		if r.Kind == "group" {
			groups[id] = append(groups[id], r.Channel)
		} else {
			c := channelDoc{Channel: r.Channel}
			if r.Via != "" {
				via := r.Via
				c.Via = &via
			}
			members[id] = append(members[id], c)
		}
		if r.Absent && !slices.Contains(unknown, r.Channel) {
			unknown = append(unknown, r.Channel)
		}
	}
	for _, id := range order {
		if ch, ok := groups[id]; ok {
			out = append(out, rightDoc{"group", id[len("group "):], ch})
		} else {
			out = append(out, rightDoc{"contact", id[len("contact "):], members[id]})
		}
	}
	if out == nil {
		out = []rightDoc{}
	}
	slices.Sort(unknown)
	writeJSON(w, http.StatusOK, map[string]any{"rights": out, "unknown_channels": unknown})
}

func (s *apiServer) getMeshMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			apiError(w, http.StatusBadRequest, "limit invalide : de 1 à 500", nil)
			return
		}
		limit = n
	}
	where, args := "", []any{}
	if v := q.Get("state"); v != "" {
		if !slices.Contains(meshMessageStates, v) {
			apiError(w, http.StatusBadRequest, "state invalide : pending, sending, sent, unknown, expired, refused ou cancelled", nil)
			return
		}
		where, args = "WHERE state = ? ", append(args, v)
	}
	list, err := queryMeshMessages(s.st.db, where+"ORDER BY id DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		writeError(w, err)
		return
	}
	type messageDoc struct {
		meshMessage
		Dest    *string `json:"dest"`
		ReplyTo *uint32 `json:"reply_to"`
		Emoji   bool    `json:"emoji"`
	}
	out := make([]messageDoc, len(list))
	for i, m := range list {
		out[i] = messageDoc{meshMessage: m, ReplyTo: m.ReplyTo, Emoji: m.Emoji}
		if m.Dest != nil {
			id := meshNodeID(*m.Dest)
			out[i].Dest = &id
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

func (s *apiServer) getMeshTrusted(w http.ResponseWriter, _ *http.Request) {
	list, err := s.st.meshTrusted()
	if err != nil {
		writeError(w, err)
		return
	}
	type trustedDoc struct {
		Node       string   `json:"node"`
		Name       string   `json:"name"`
		PublicKey  string   `json:"public_key"`
		KeyPrefix  string   `json:"key_prefix"`
		KeyChanged bool     `json:"key_changed"`
		Created    instant  `json:"created_at"`
		LastSeen   *instant `json:"last_seen"`
	}
	out := make([]trustedDoc, len(list))
	for i, n := range list {
		out[i] = trustedDoc{meshNodeID(n.Num), n.Name, meshFingerprint(n.PublicKey), meshKeyPrefix(n.PublicKey),
			n.KeyChanged, n.Created, n.LastSeen}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trusted": out})
}

// getMeshReplies lists the direct messages received from the trusted
// nodes, never their text: the contact is read with its SMS.
func (s *apiServer) getMeshReplies(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			apiError(w, http.StatusBadRequest, "limit invalide : de 1 à 500", nil)
			return
		}
		limit = n
	}
	where, args := "", []any{}
	if v := q.Get("result"); v != "" {
		if v != "queued" && v != "refused" {
			apiError(w, http.StatusBadRequest, "result invalide : queued ou refused", nil)
			return
		}
		where, args = "WHERE r.result = ? ", append(args, v)
	}
	type replyDoc struct {
		ID         int64   `json:"id"`
		Node       string  `json:"node"`
		PacketID   uint32  `json:"packet_id"`
		PKI        bool    `json:"pki"`
		ReplyID    *uint32 `json:"reply_id"`
		ReceivedAt instant `json:"received_at"`
		Result     string  `json:"result"`
		Cause      *string `json:"cause"`
		Batch      *int64  `json:"batch"`
		InboxID    *int64  `json:"inbox_id"`
		SMSID      *int64  `json:"sms_id"`
		SMSState   *string `json:"sms_state"`
		Ack        string  `json:"ack"`
	}
	out := []replyDoc{}
	if s.st.schema >= meshReplySchema {
		rows, err := s.st.db.Query(`SELECT r.id, r.node, r.packet_id, r.pki, r.reply_id, r.received_at, r.result, r.cause,
			r.batch, (SELECT min(m.inbox_id) FROM mesh_message m WHERE m.batch = r.batch), r.sms_id, s.state, r.ack
			FROM mesh_rx r LEFT JOIN sms s ON s.id = r.sms_id `+where+`ORDER BY r.id DESC LIMIT ?`, append(args, limit)...)
		if err != nil {
			writeError(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var (
				d                   replyDoc
				node                uint32
				reply               sql.NullInt64
				at                  string
				cause, state        sql.NullString
				batch, inbox, smsID sql.NullInt64
			)
			if err := rows.Scan(&d.ID, &node, &d.PacketID, &d.PKI, &reply, &at, &d.Result, &cause, &batch, &inbox, &smsID,
				&state, &d.Ack); err != nil {
				writeError(w, err)
				return
			}
			var err error
			if d.ReceivedAt, err = parseTS(at); err != nil {
				writeError(w, err)
				return
			}
			d.Node = meshNodeID(node)
			if reply.Valid {
				v := uint32(reply.Int64)
				d.ReplyID = &v
			}
			d.Cause, d.SMSState = nullString(cause), nullString(state)
			d.Batch, d.InboxID, d.SMSID = nullInt64(batch), nullInt64(inbox), nullInt64(smsID)
			out = append(out, d)
		}
		if err := rows.Err(); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"replies": out})
}

func nullString(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func nullInt64(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}
