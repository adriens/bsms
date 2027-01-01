package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"
)

var (
	errMeshNoNode = errors.New("mesh.node n'est pas réglé : bsms config set mesh.node /dev/ttyACM0 (ou hôte:port)")
	errMeshBusy   = errors.New("une autre passe mesh est en cours sur cette base")
)

// meshDialTimeout bounds the opening of the link to the node.
var meshDialTimeout = 5 * time.Second

// meshSleep waits between two chunks; the tests move their clock instead.
var meshSleep = sleepCtx

// acquireMeshLock takes <db>.mesh.lock: one pass at a time per database.
func acquireMeshLock(ctx context.Context, db string) (func(), error) {
	return acquireLock(ctx, filepath.Dir(db), filepath.Base(db)+".mesh.lock", "verrou mesh", errMeshBusy)
}

// meshConnect opens a session with the node of the settings, or with the
// simulated node of a demo database, which never opens the network (FR-015).
func (st *store) meshConnect(ctx context.Context, cfg meshConfig) (*meshSession, string, error) {
	var (
		rw   io.ReadWriteCloser
		addr string
		err  error
	)
	if st.demo {
		addr = "démo"
		rw, err = newDemoSimNode().dial()
	} else {
		if cfg.Node == "" {
			return nil, "", errMeshNoNode
		}
		a, perr := parseMeshNode(cfg.Node)
		if perr != nil {
			return nil, "", perr
		}
		addr = a.String()
		rw, err = dialMesh(ctx, a, meshDialTimeout)
	}
	if err != nil {
		return nil, addr, meshUnreachableError{addr, err}
	}
	s, err := startMeshSession(ctx, rw)
	if err != nil {
		return nil, addr, meshUnreachableError{addr, err}
	}
	return s, addr, nil
}

// meshRefresh opens a session only to read the node's channels and nodes
// again.
func (st *store) meshRefresh(ctx context.Context, cfg meshConfig) (*meshSession, error) {
	s, _, err := st.meshConnect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer s.close()
	_, err = st.change(func(tx *sql.Tx, _ func(event)) error {
		if err := replaceMeshChannels(tx, channelsFromNode(s.Channels, s.Preset, st.now())); err != nil {
			return err
		}
		if st.schema < meshReplySchema {
			return nil
		}
		return replaceMeshNodes(tx, s.NodeNum, s.Nodes, st.now())
	})
	return s, err
}

// meshPassResult is the outcome of one mesh pass.
type meshPassResult struct {
	Node     string    // !xxxxxxxx, when a session was opened
	Sent     int       // chunks delivered to the node
	Unknown  int       // chunks whose fate is unknown
	Refused  int       // chunks refused (channel gone)
	Expired  int       // chunks past their deadline
	Pending  int       // chunks still waiting after the pass
	ResumeAt time.Time // rate reached: when a slot frees up
	Err      error     // node unreachable, link cut…
}

// lastMeshEvent returns the latest of the given events in the journal.
func lastMeshEvent(q querier, names ...string) (string, error) {
	var name string
	args := make([]any, len(names))
	marks := ""
	for i, n := range names {
		args[i] = n
		if i > 0 {
			marks += ", "
		}
		marks += "?"
	}
	err := q.QueryRow(`SELECT name FROM event WHERE name IN (`+marks+`) ORDER BY seq DESC LIMIT 1`, args...).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// meshEvent is an event about a chunk, or a batch when count > 1.
func meshEvent(name string, m meshMessage, count int, cause string) event {
	e := event{Event: name, Ref: m.Batch, Channel: m.Channel, Count: count, Cause: cause}
	if count == 1 {
		e.Ref = m.ID
	}
	if m.InboxID != nil {
		e.ID = *m.InboxID
	}
	if m.Dest != nil {
		e.Node = meshNodeID(*m.Dest)
	}
	return e
}

// meshPass sends the mesh queue (research.md R5, R6, R10): under the mesh
// lock, leftover sending → unknown, expired chunks, rate, then one session
// sending the pending chunks in order, spaced by mesh.spacing.
func (st *store) meshPass(ctx context.Context) (meshPassResult, error) {
	var r meshPassResult
	release, err := acquireMeshLock(ctx, st.path)
	if err != nil {
		return r, err
	}
	defer release()
	cfg, err := loadMeshConfig(st.db)
	if err != nil {
		return r, err
	}
	if err := st.meshSweep(&r); err != nil {
		return r, err
	}
	pending, err := queryMeshMessages(st.db, `WHERE state = 'pending' ORDER BY (origin = 'ack') DESC, id`)
	if err != nil || len(pending) == 0 {
		return r, err
	}
	r.Pending = len(pending)
	if pending[0].Origin != "ack" {
		if limited, err := st.meshRateLimited(cfg, &r); err != nil || limited {
			return r, err
		}
	}

	s, _, err := st.meshConnect(ctx, cfg)
	if errors.Is(err, errMeshNoNode) {
		return r, err
	}
	if err != nil {
		r.Err = err
		cause := err.Error()
		var ue meshUnreachableError
		if errors.As(err, &ue) {
			cause = meshCause(ue.cause) // without the address, that the journal would scrub
		}
		return r, st.meshNodeState("mesh_node_lost", cause)
	}
	defer s.close()
	r.Node = s.nodeName()
	if err := st.meshOpened(s); err != nil {
		return r, err
	}
	return r, st.meshSendQueue(ctx, s, cfg, &r)
}

// meshOpened copies the channels and the nodes of a new session, and
// records mesh_node_back after a failure.
func (st *store) meshOpened(s *meshSession) error {
	now := st.now()
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		if err := replaceMeshChannels(tx, channelsFromNode(s.Channels, s.Preset, now)); err != nil {
			return err
		}
		if st.schema < meshReplySchema {
			return nil
		}
		return replaceMeshNodes(tx, s.NodeNum, s.Nodes, now)
	}); err != nil {
		return err
	}
	return st.meshNodeState("mesh_node_back", "")
}

// meshSendQueue sends the pending chunks on the session, the acks first
// (research.md R9), spaced by mesh.spacing; mesh.rate only counts the
// chunks of texts, not the acks.
func (st *store) meshSendQueue(ctx context.Context, s *meshSession, cfg meshConfig, r *meshPassResult) error {
	pending, err := queryMeshMessages(st.db, `WHERE state = 'pending' ORDER BY (origin = 'ack') DESC, id`)
	if err != nil {
		return err
	}
	r.Pending = len(pending)
	index := map[string]int{}
	for _, c := range channelsFromNode(s.Channels, s.Preset, st.now()) {
		index[c.Key] = c.Index
	}

	refused := map[int64]bool{}
	cancelled := map[uint32]bool{}
	for _, m := range pending {
		if refused[m.Batch] || (m.Dest != nil && cancelled[*m.Dest]) {
			continue
		}
		var send func(id uint32) (meshOutcome, int32, error)
		if m.Channel == meshDirect && m.Dest != nil {
			dest := *m.Dest
			key, ok, err := meshTrustedKey(st.db, dest)
			if err != nil {
				return err
			}
			if !ok {
				var n int
				if _, err := st.change(func(tx *sql.Tx, rec func(event)) error {
					n, err = meshCancelDest(tx, rec, dest)
					return err
				}); err != nil {
					return err
				}
				cancelled[dest] = true
				r.Pending -= n
				continue
			}
			var replyTo uint32
			if m.ReplyTo != nil {
				replyTo = *m.ReplyTo
			}
			send = func(id uint32) (meshOutcome, int32, error) {
				return s.sendDirect(ctx, dest, key, id, m.Text, replyTo, m.Emoji)
			}
		} else {
			idx, ok := index[m.Channel]
			if !ok {
				n, err := st.meshRefuse(m, "canal inconnu du nœud", 0)
				if err != nil {
					return err
				}
				refused[m.Batch] = true
				r.Refused += n
				r.Pending -= n
				continue
			}
			send = func(id uint32) (meshOutcome, int32, error) { return s.send(ctx, idx, id, m.Text) }
		}
		if m.Origin != "ack" {
			if limited, err := st.meshRateLimited(cfg, r); err != nil || limited {
				return err
			}
		}
		if err := st.meshSpace(ctx, cfg); err != nil {
			return nil // pending: the caller's deadline
		}
		outcome, err := st.meshSendChunk(m, send)
		if err != nil && outcome != meshLost {
			return err
		}
		switch outcome {
		case meshAccepted:
			r.Sent++
			r.Pending--
		case meshKeyRefused:
			n, err := st.meshRefuse(m, meshKeyCause, m.ID)
			if err != nil {
				return err
			}
			refused[m.Batch] = true
			r.Refused += n
			r.Pending -= n
		case meshDeclined:
			return nil
		case meshLost:
			r.Unknown++
			r.Pending--
			r.Err = err
			return nil
		}
	}
	return nil
}

// meshSweep turns the leftover sending chunks into unknown, and the pending
// chunks past their deadline into expired.
func (st *store) meshSweep(r *meshPassResult) error {
	now := st.now()
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		stuck, err := queryMeshMessages(tx, `WHERE state = 'sending' ORDER BY id`)
		if err != nil {
			return err
		}
		for _, m := range stuck {
			const cause = "interrompu pendant l'envoi"
			if _, err := tx.Exec(`UPDATE mesh_message SET state = 'unknown', cause = ? WHERE id = ?`, cause, m.ID); err != nil {
				return err
			}
			rec(meshEvent("mesh_unknown", m, 1, cause))
			r.Unknown++
		}
		late, err := queryMeshMessages(tx, `WHERE state = 'pending' AND deadline <= ? ORDER BY id`, ts(now))
		if err != nil {
			return err
		}
		batches := map[int64][]meshMessage{}
		var order []int64
		for _, m := range late {
			if batches[m.Batch] == nil {
				order = append(order, m.Batch)
			}
			batches[m.Batch] = append(batches[m.Batch], m)
		}
		for _, b := range order {
			list := batches[b]
			const cause = "échéance dépassée"
			if _, err := tx.Exec(`UPDATE mesh_message SET state = 'expired', cause = ?
				WHERE batch = ? AND state = 'pending' AND deadline <= ?`, cause, b, ts(now)); err != nil {
				return err
			}
			rec(meshEvent("mesh_expired", list[0], len(list), cause))
			r.Expired += len(list)
		}
		return nil
	})
	return err
}

// meshRateLimited tells whether mesh.rate chunks were sent in the last hour;
// mesh_rate_limited is recorded once per blocking, mesh_resumed after it.
func (st *store) meshRateLimited(cfg meshConfig, r *meshPassResult) (bool, error) {
	now := st.now()
	var (
		count  int
		oldest sql.NullString
	)
	err := st.db.QueryRow(`SELECT count(*), min(sent_at) FROM mesh_message WHERE state = 'sent' AND sent_at > ?
		AND origin IN ('send', 'sms')`,
		ts(now.Add(-time.Hour))).Scan(&count, &oldest)
	if err != nil {
		return false, err
	}
	last, err := lastMeshEvent(st.db, "mesh_rate_limited", "mesh_resumed")
	if err != nil {
		return false, err
	}
	if count < cfg.Rate {
		if last == "mesh_rate_limited" {
			_, err = st.record(event{Event: "mesh_resumed"})
		}
		return false, err
	}
	if oldest.Valid {
		t, err := parseTS(oldest.String)
		if err != nil {
			return true, err
		}
		r.ResumeAt = t.Add(time.Hour)
	}
	if last != "mesh_rate_limited" {
		_, err = st.record(event{Event: "mesh_rate_limited", Count: r.Pending,
			Cause: fmt.Sprintf("%d par heure atteint, reprise à %s", cfg.Rate, r.ResumeAt.Local().Format("15:04"))})
	}
	return true, err
}

// meshNodeState records mesh_node_lost on the first failure, and
// mesh_node_back on the first success after it.
func (st *store) meshNodeState(name, cause string) error {
	last, err := lastMeshEvent(st.db, "mesh_node_lost", "mesh_node_back")
	if err != nil {
		return err
	}
	if last == name || (last == "" && name == "mesh_node_back") {
		return nil
	}
	_, err = st.record(event{Event: name, Cause: cause})
	return err
}

// meshRefuse refuses the pending chunks of m's text (channel gone, key of
// the node refused), with the chunk sent, if any.
func (st *store) meshRefuse(m meshMessage, cause string, sent int64) (int, error) {
	var n int
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		res, err := tx.Exec(`UPDATE mesh_message SET state = 'refused', cause = ?
			WHERE batch = ? AND (state = 'pending' OR id = ?)`, cause, m.Batch, sent)
		if err != nil {
			return err
		}
		c, _ := res.RowsAffected()
		n = int(c)
		rec(meshEvent("mesh_refused", m, n, cause))
		return nil
	})
	return n, err
}

// meshSpace waits until mesh.spacing has passed since the last chunk sent.
func (st *store) meshSpace(ctx context.Context, cfg meshConfig) error {
	var last sql.NullString
	if err := st.db.QueryRow(`SELECT max(sent_at) FROM mesh_message WHERE sent_at IS NOT NULL`).Scan(&last); err != nil {
		return err
	}
	if !last.Valid {
		return nil
	}
	t, err := parseTS(last.String)
	if err != nil {
		return err
	}
	if wait := t.Add(cfg.Spacing).Sub(st.now()); wait > 0 {
		return meshSleep(ctx, wait)
	}
	return nil
}

// meshSendChunk sends one chunk: sending is written before the link, so a
// crash leaves a trace; then sent, pending again, or unknown (R5).
func (st *store) meshSendChunk(m meshMessage, send func(id uint32) (meshOutcome, int32, error)) (meshOutcome, error) {
	id := randomMeshID()
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		_, err := tx.Exec(`UPDATE mesh_message SET state = 'sending', attempts = attempts + 1, packet_id = ?
			WHERE id = ?`, int64(id), m.ID)
		return err
	}); err != nil {
		return meshDeclined, err
	}
	outcome, res, sendErr := send(id)
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		switch outcome {
		case meshKeyRefused: // the caller refuses the text
			return nil
		case meshAccepted:
			if _, err := tx.Exec(`UPDATE mesh_message SET state = 'sent', sent_at = ?, cause = NULL WHERE id = ?`,
				ts(st.now()), m.ID); err != nil {
				return err
			}
			rec(meshEvent("mesh_sent", m, 1, ""))
		case meshDeclined:
			_, err := tx.Exec(`UPDATE mesh_message SET state = 'pending', cause = ? WHERE id = ?`,
				fmt.Sprintf("refusé par le nœud (code %d), nouvel essai", res), m.ID)
			return err
		default:
			cause := "lien coupé après l'envoi"
			if sendErr != nil {
				cause = meshCause(sendErr)
			}
			if _, err := tx.Exec(`UPDATE mesh_message SET state = 'unknown', cause = ? WHERE id = ?`, cause, m.ID); err != nil {
				return err
			}
			rec(meshEvent("mesh_unknown", m, 1, cause))
		}
		return nil
	})
	if err != nil {
		return meshDeclined, err
	}
	return outcome, sendErr
}

// meshDisable turns the forwarding and the replies off, and cancels the
// pending chunks that came from SMS and the acks; those of mesh send stay
// (research.md R10).
func meshDisable(tx *sql.Tx, rec func(event), cause string, now time.Time) (int, error) {
	if err := putSetting(tx, meshEnabledS, "false"); err != nil {
		return 0, err
	}
	if err := putSetting(tx, meshUntilS, ""); err != nil {
		return 0, err
	}
	if st, err := getSetting(tx, meshRepliesS); err != nil {
		return 0, err
	} else if st == "true" {
		replyCause := "manual"
		if cause == "échéance" {
			replyCause = "deadline"
		}
		if err := setMeshReplies(tx, false, replyCause, 0, now); err != nil {
			return 0, err
		}
	}
	res, err := tx.Exec(`UPDATE mesh_message SET state = 'cancelled', cause = 'transfert désactivé'
		WHERE origin IN ('sms', 'ack') AND state = 'pending'`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if _, err := tx.Exec(`UPDATE mesh_rx SET ack = 'done' WHERE ack = 'waiting'`); err != nil {
		return 0, err
	}
	rec(event{Event: "mesh_disabled", Count: int(n), Cause: cause})
	if n > 0 {
		rec(event{Event: "mesh_cancelled", Count: int(n), Cause: "transfert désactivé"})
	}
	return int(n), nil
}

// meshCheckDeadline turns the forwarding off once mesh.until has passed.
func (st *store) meshCheckDeadline() error {
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		cfg, err := loadMeshConfig(tx)
		if err != nil || !cfg.Enabled || cfg.active(st.now()) {
			return err
		}
		_, err = meshDisable(tx, rec, "échéance", st.now())
		return err
	})
	return err
}

var (
	meshLoopEvery = time.Second     // pace of serve's mesh loop
	meshRetry     = time.Minute     // node unreachable: next try
	meshQuiet     = 5 * time.Minute // no node set: next look
)

// meshServe runs the mesh side of bsms serve until ctx is done: the
// permanent session of meshLink when replies can come, else meshLoop.
func (st *store) meshServe(ctx context.Context, warn func(string)) {
	for ctx.Err() == nil {
		if st.meshLinkWanted() {
			st.meshLink(ctx, warn)
		} else {
			st.meshLoop(ctx, warn)
		}
	}
}

// meshLinkWanted tells whether serve keeps a session with the node
// (research.md R4): forwarding active, a node, and a trusted node.
func (st *store) meshLinkWanted() bool {
	if st.schema < meshReplySchema {
		return false
	}
	cfg, err := loadMeshConfig(st.db)
	if err != nil || !cfg.active(st.now()) || (cfg.Node == "" && !st.demo) {
		return false
	}
	var trusted bool
	err = st.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM mesh_trust)`).Scan(&trusted)
	return err == nil && trusted
}

// meshLinkMode is "permanent" while bsms serve holds the link with the
// node, "on_demand" otherwise (contracts/cli.md, lien).
func (st *store) meshLinkMode() string {
	if _, ok := readServeState(st.path); ok && st.meshLinkWanted() {
		return "permanent"
	}
	return "on_demand"
}

// meshOnText receives the text packets heard by meshLink: meshReceive
// (mesh_reply.go); nil: they are ignored.
var meshOnText func(st *store, own uint32, p meshPacket) error

// meshLink keeps one session with the node, under the mesh lock, while
// meshLinkWanted: the queue goes every meshLoopEvery on it, the packets and
// node_info heard go to the hooks. A lost link is tried again every
// meshRetry.
func (st *store) meshLink(ctx context.Context, warn func(string)) {
	release, err := acquireMeshLock(ctx, st.path)
	if err != nil {
		return // ctx done
	}
	defer release()
	for ctx.Err() == nil && st.meshLinkWanted() {
		if err := st.meshCheckDeadline(); err != nil {
			warn("mesh : " + err.Error())
		}
		cfg, err := loadMeshConfig(st.db)
		if err != nil {
			warn("mesh : " + err.Error())
			sleepCtx(ctx, meshRetry)
			continue
		}
		s, _, err := st.meshConnect(ctx, cfg)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			cause := err.Error()
			var ue meshUnreachableError
			if errors.As(err, &ue) {
				cause = meshCause(ue.cause)
			}
			if err := st.meshNodeState("mesh_node_lost", cause); err != nil {
				warn("mesh : " + err.Error())
			}
			var r meshPassResult
			if err := st.meshSweep(&r); err != nil {
				warn("mesh : " + err.Error())
			}
			sleepCtx(ctx, meshRetry)
			continue
		}
		if !st.meshLinkSession(ctx, s, warn) {
			return
		}
		sleepCtx(ctx, meshRetry)
	}
}

// meshLinkSession serves one session; true when the link was lost, false
// when it was closed (ctx done, meshLinkWanted no more).
func (st *store) meshLinkSession(ctx context.Context, s *meshSession, warn func(string)) bool {
	if err := st.meshOpened(s); err != nil {
		warn("mesh : " + err.Error())
	}
	own := s.NodeNum
	s.listen(func(p meshPacket) {
		if p.Portnum != meshTextPort || meshOnText == nil {
			return
		}
		if err := meshOnText(st, own, p); err != nil {
			warn("mesh : " + err.Error())
		}
	}, func(info meshNodeInfo) {
		if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
			return upsertMeshNode(tx, own, info, st.now())
		}); err != nil {
			warn("mesh : " + err.Error())
		}
	})
	tick := time.NewTicker(meshLoopEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			s.close()
			return false
		case <-s.lost():
			s.abort()
			cause := "lien coupé"
			if err := s.readErr(); err != nil {
				cause = meshCause(err)
			}
			if err := st.meshNodeState("mesh_node_lost", cause); err != nil {
				warn("mesh : " + err.Error())
			}
			return true
		case <-tick.C:
		}
		if !st.meshLinkWanted() {
			s.close()
			return false
		}
		if err := st.meshCheckDeadline(); err != nil {
			warn("mesh : " + err.Error())
		}
		if err := st.meshAckFinal(); err != nil {
			warn("mesh : " + err.Error())
		}
		cfg, err := loadMeshConfig(st.db)
		if err == nil {
			var r meshPassResult
			if err = st.meshSweep(&r); err == nil {
				err = st.meshSendQueue(ctx, s, cfg, &r)
			}
		}
		if err != nil {
			warn("mesh : " + err.Error())
		}
		s.keepAlive()
	}
}

// meshLoop sends the mesh queue for bsms serve until ctx is done, or until
// meshLink should take over.
func (st *store) meshLoop(ctx context.Context, warn func(string)) {
	for ctx.Err() == nil {
		if st.meshLinkWanted() {
			return
		}
		wait := meshLoopEvery
		if err := st.meshCheckDeadline(); err != nil {
			warn("mesh : " + err.Error())
		}
		r, err := st.meshPass(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, errMeshNoNode):
			wait = meshQuiet
		case errors.Is(err, errMeshBusy):
		case err != nil:
			warn("mesh : " + err.Error())
			wait = meshRetry
		case r.Err != nil && r.Pending > 0:
			wait = meshRetry
		case !r.ResumeAt.IsZero():
			wait = max(time.Until(r.ResumeAt), meshLoopEvery)
		}
		// A long wait ends when meshLink should take over.
		for end := time.Now().Add(wait); ctx.Err() == nil && time.Now().Before(end); {
			sleepCtx(ctx, min(time.Until(end), meshLoopEvery))
			if st.meshLinkWanted() {
				return
			}
		}
	}
}
