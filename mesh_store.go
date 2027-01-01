package main

import (
	"database/sql"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// meshMigration is migration 9 (data-model.md): the mesh queue, the copy of
// the node's channels, the rights, and the channel of the events.
const meshMigration = `
CREATE TABLE IF NOT EXISTS mesh_message (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	batch      INTEGER NOT NULL,
	part       INTEGER NOT NULL,
	parts      INTEGER NOT NULL CHECK (parts BETWEEN 1 AND 8),
	origin     TEXT NOT NULL CHECK (origin IN ('send', 'sms')),
	inbox_id   INTEGER REFERENCES inbox (id) ON DELETE SET NULL,
	channel    TEXT NOT NULL,
	text       TEXT NOT NULL,
	state      TEXT NOT NULL CHECK (state IN ('pending', 'sending', 'sent', 'unknown', 'expired', 'refused', 'cancelled')),
	created_at TEXT NOT NULL,
	deadline   TEXT NOT NULL,
	attempts   INTEGER NOT NULL DEFAULT 0,
	packet_id  INTEGER,
	sent_at    TEXT,
	cause      TEXT CHECK (cause IS NULL OR length(cause) <= 200),
	CHECK (part BETWEEN 1 AND parts)
);
CREATE INDEX IF NOT EXISTS mesh_message_state ON mesh_message (state, id);
CREATE INDEX IF NOT EXISTS mesh_message_sent ON mesh_message (sent_at) WHERE sent_at IS NOT NULL;
CREATE TABLE IF NOT EXISTS mesh_channel (
	idx     INTEGER PRIMARY KEY CHECK (idx BETWEEN 0 AND 7),
	name    TEXT NOT NULL,
	key     TEXT NOT NULL UNIQUE,
	role    TEXT NOT NULL CHECK (role IN ('primary', 'secondary')),
	seen_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS mesh_right (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	contact_id INTEGER REFERENCES contact (id) ON DELETE CASCADE,
	group_id   INTEGER REFERENCES contact_group (id) ON DELETE CASCADE,
	channel    TEXT NOT NULL,
	created_at TEXT NOT NULL,
	CHECK ((contact_id IS NULL) <> (group_id IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS mesh_right_contact ON mesh_right (contact_id, channel) WHERE contact_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS mesh_right_group ON mesh_right (group_id, channel) WHERE group_id IS NOT NULL;
ALTER TABLE event ADD COLUMN channel TEXT;
`

// meshSchema is the first schema with the mesh tables.
const meshSchema = 9

const meshPublic = "pub" // key of the primary channel

// Settings of the mesh forwarding (data-model.md, État et réglages).
const (
	meshNodeS     = "mesh.node"
	meshChannelS  = "mesh.channel"
	meshMaxPartsS = "mesh.max_parts"
	meshRateS     = "mesh.rate"
	meshSpacingS  = "mesh.spacing"
	meshTTLS      = "mesh.ttl"
	meshEnabledS  = "mesh.enabled"
	meshSinceS    = "mesh.since"
	meshUntilS    = "mesh.until"
)

const (
	defaultMeshMaxParts = 3
	defaultMeshRate     = 20
	defaultMeshSpacing  = 10 * time.Second
	defaultMeshTTL      = 6 * time.Hour
	defaultMeshTCPPort  = "4403"
)

// meshState is written by bsms mesh on/off only, never by config set.
func meshState(string) error {
	return usagef("réglage géré par bsms mesh : utilise bsms mesh on/off")
}

// isMeshState tells whether a setting is written by mesh on/off only.
func isMeshState(name string) bool {
	return name == meshEnabledS || name == meshSinceS || name == meshUntilS
}

// meshAddr is where the node is: a serial port (absolute path) or TCP.
type meshAddr struct {
	Serial bool
	Path   string // serial port
	Host   string // host:port
}

func (m meshAddr) String() string {
	if m.Serial {
		return m.Path
	}
	return m.Host
}

// kind is "série" or "tcp".
func (m meshAddr) kind() string {
	if m.Serial {
		return "série"
	}
	return "tcp"
}

// parseMeshNode reads mesh.node: /path for a serial port, otherwise
// host[:port], 4403 by default (research.md R3).
func parseMeshNode(s string) (meshAddr, error) {
	bad := usagef("nœud Meshtastic invalide : %q (un port série /dev/ttyACM0, ou hôte[:port], ex. 192.0.2.10 ou meshtastic.local:4403)", s)
	if s == "" || strings.ContainsFunc(s, unicode.IsSpace) {
		return meshAddr{}, bad
	}
	if strings.HasPrefix(s, "/") {
		return meshAddr{Serial: true, Path: s}, nil
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		if strings.Count(s, ":") > 1 && !strings.HasPrefix(s, "[") { // bare IPv6
			host, port = s, defaultMeshTCPPort
		} else if strings.Contains(s, ":") {
			return meshAddr{}, bad
		} else {
			host, port = s, defaultMeshTCPPort
		}
	}
	if n, err := strconv.Atoi(port); host == "" || err != nil || n < 1 || n > 65535 {
		return meshAddr{}, bad
	}
	return meshAddr{Host: net.JoinHostPort(host, port)}, nil
}

// meshKey is the key of a channel name: lower case, pub for the primary one.
func meshKey(name string) string { return strings.ToLower(name) }

// validMeshChannel checks a channel name typed by the user: 1 to 11 bytes
// (the limit of Meshtastic), no space.
func validMeshChannel(s string) error {
	if s == "" || len(s) > 11 || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsSpace) {
		return usagef("canal mesh invalide : %q (1 à 11 caractères, sans espace ; pub pour le public)", s)
	}
	return nil
}

func parseIntRange(what, s string, def, lo, hi int) (int, error) {
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < lo || n > hi {
		return 0, usagef("%s invalide : %q (de %d à %d)", what, s, lo, hi)
	}
	return n, nil
}

func parseMeshMaxParts(s string) (int, error) {
	return parseIntRange("nombre de messages mesh par texte", s, defaultMeshMaxParts, 1, 8)
}

func parseMeshRate(s string) (int, error) {
	return parseIntRange("débit mesh (messages par heure)", s, defaultMeshRate, 1, 120)
}

func parseMeshSpacing(s string) (time.Duration, error) {
	if s == "" {
		return defaultMeshSpacing, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 2*time.Second || d > 10*time.Minute {
		return 0, usagef("espacement mesh invalide : %q (une durée de 2s à 10m, ex. 10s)", s)
	}
	return d, nil
}

func parseMeshTTL(s string) (time.Duration, error) {
	if s == "" {
		return defaultMeshTTL, nil
	}
	d, err := parseDays(s)
	if err != nil || d < time.Minute || d > 7*24*time.Hour {
		return 0, usagef("durée de vie mesh invalide : %q (de 1m à 7d, ex. 6h)", s)
	}
	return d, nil
}

// meshConfig is the mesh settings, read once per pass.
type meshConfig struct {
	Node     string // raw mesh.node, "" when not set
	Channel  string
	MaxParts int
	Rate     int
	Spacing  time.Duration
	TTL      time.Duration
	Enabled  bool
	Since    time.Time
	Until    time.Time
}

// active tells whether SMS are forwarded at t: enabled and before the
// deadline, if any.
func (c meshConfig) active(t time.Time) bool {
	return c.Enabled && (c.Until.IsZero() || t.Before(c.Until))
}

func loadMeshConfig(q querier) (meshConfig, error) {
	var c meshConfig
	v := map[string]string{}
	for _, name := range []string{meshNodeS, meshChannelS, meshMaxPartsS, meshRateS, meshSpacingS, meshTTLS,
		meshEnabledS, meshSinceS, meshUntilS} {
		s, err := getSetting(q, name)
		if err != nil {
			return c, err
		}
		v[name] = s
	}
	var err error
	c.Node, c.Channel, c.Enabled = v[meshNodeS], v[meshChannelS], v[meshEnabledS] == "true"
	if c.MaxParts, err = parseMeshMaxParts(v[meshMaxPartsS]); err != nil {
		return c, err
	}
	if c.Rate, err = parseMeshRate(v[meshRateS]); err != nil {
		return c, err
	}
	if c.Spacing, err = parseMeshSpacing(v[meshSpacingS]); err != nil {
		return c, err
	}
	if c.TTL, err = parseMeshTTL(v[meshTTLS]); err != nil {
		return c, err
	}
	if s := v[meshSinceS]; s != "" {
		t, _ := parseTS(s)
		c.Since = t.Time
	}
	if s := v[meshUntilS]; s != "" {
		t, _ := parseTS(s)
		c.Until = t.Time
	}
	return c, nil
}

// putSetting writes a setting without validation (internal states).
func putSetting(q interface {
	Exec(string, ...any) (sql.Result, error)
}, name, value string) error {
	if value == "" {
		_, err := q.Exec(`DELETE FROM setting WHERE name = ?`, name)
		return err
	}
	_, err := q.Exec(`INSERT INTO setting (name, value) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, value)
	return err
}

// meshChannel is a channel of the node, as last read (table mesh_channel).
type meshChannel struct {
	Index  int     `json:"index"`
	Name   string  `json:"name"`
	Key    string  `json:"key"`
	Role   string  `json:"role"`
	SeenAt instant `json:"seen_at"`
}

// display is the name shown: the key, and the preset for the public one.
func (c meshChannel) display() string {
	if c.Key == meshPublic && c.Name != "" && meshKey(c.Name) != meshPublic {
		return meshPublic + " (" + c.Name + ")"
	}
	return c.Key
}

// channelsFromNode turns the channels read from the node into the copy:
// disabled ones are dropped, the primary one is pub, named after the preset
// when it has no name (research.md R6).
func channelsFromNode(list []meshChannelInfo, preset int32, now time.Time) []meshChannel {
	var out []meshChannel
	seen := map[string]bool{}
	for _, c := range list {
		if c.Index < 0 || c.Index > 7 {
			continue
		}
		mc := meshChannel{Index: c.Index, Name: c.Name, Key: meshKey(c.Name), SeenAt: instant{now}}
		switch c.Role {
		case meshRolePrimary:
			mc.Role, mc.Key = "primary", meshPublic
			if mc.Name == "" {
				mc.Name = meshPresetName(preset)
			}
		case meshRoleSecondary:
			mc.Role = "secondary"
			if mc.Key == "" || mc.Key == meshPublic {
				continue // unreachable by name
			}
		default:
			continue
		}
		if seen[mc.Key] {
			continue
		}
		seen[mc.Key] = true
		out = append(out, mc)
	}
	return out
}

// replaceMeshChannels replaces the copy of the node's channels.
func replaceMeshChannels(tx *sql.Tx, list []meshChannel) error {
	if _, err := tx.Exec(`DELETE FROM mesh_channel`); err != nil {
		return err
	}
	for _, c := range list {
		if _, err := tx.Exec(`INSERT INTO mesh_channel (idx, name, key, role, seen_at) VALUES (?, ?, ?, ?, ?)`,
			c.Index, c.Name, c.Key, c.Role, ts(c.SeenAt.Time)); err != nil {
			return err
		}
	}
	return nil
}

func (st *store) meshChannels() ([]meshChannel, error) {
	rows, err := st.db.Query(`SELECT idx, name, key, role, seen_at FROM mesh_channel ORDER BY idx`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []meshChannel{}
	for rows.Next() {
		var (
			c    meshChannel
			seen string
		)
		if err := rows.Scan(&c.Index, &c.Name, &c.Key, &c.Role, &seen); err != nil {
			return nil, err
		}
		if c.SeenAt, err = parseTS(seen); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// meshMessage is a chunk of the mesh queue (table mesh_message).
type meshMessage struct {
	ID       int64    `json:"id"`
	Batch    int64    `json:"batch"`
	Part     int      `json:"part"`
	Parts    int      `json:"parts"`
	Origin   string   `json:"origin"`
	InboxID  *int64   `json:"inbox_id"`
	Channel  string   `json:"channel"`
	Text     string   `json:"-"`
	Bytes    int      `json:"bytes"`
	State    string   `json:"state"`
	Created  instant  `json:"created_at"`
	Deadline instant  `json:"deadline"`
	Attempts int      `json:"attempts"`
	PacketID uint32   `json:"-"`
	SentAt   *instant `json:"sent_at"`
	Cause    *string  `json:"cause"`
}

const meshMessageColumns = `id, batch, part, parts, origin, inbox_id, channel, text, state, created_at, deadline,
	attempts, packet_id, sent_at, cause`

func scanMeshMessage(row scanner) (meshMessage, error) {
	var (
		m                 meshMessage
		inbox, packet     sql.NullInt64
		created, deadline string
		sent, cause       sql.NullString
	)
	err := row.Scan(&m.ID, &m.Batch, &m.Part, &m.Parts, &m.Origin, &inbox, &m.Channel, &m.Text, &m.State,
		&created, &deadline, &m.Attempts, &packet, &sent, &cause)
	if err != nil {
		return m, err
	}
	m.Bytes = len(m.Text)
	if inbox.Valid {
		m.InboxID = &inbox.Int64
	}
	m.PacketID = uint32(packet.Int64)
	if m.Created, err = parseTS(created); err != nil {
		return m, err
	}
	if m.Deadline, err = parseTS(deadline); err != nil {
		return m, err
	}
	if sent.Valid {
		t, err := parseTS(sent.String)
		if err != nil {
			return m, err
		}
		m.SentAt = &t
	}
	if cause.Valid {
		m.Cause = &cause.String
	}
	return m, nil
}

func queryMeshMessages(q querier, where string, args ...any) ([]meshMessage, error) {
	rows, err := q.Query(`SELECT `+meshMessageColumns+` FROM mesh_message `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []meshMessage{}
	for rows.Next() {
		m, err := scanMeshMessage(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// meshBatch returns the chunks of a text, in order.
func (st *store) meshBatch(batch int64) ([]meshMessage, error) {
	return queryMeshMessages(st.db, `WHERE batch = ? ORDER BY part`, batch)
}

// enqueueMesh queues the chunks of a text; the batch is the id of the first.
func enqueueMesh(tx *sql.Tx, origin string, inboxID int64, channel string, chunks []string, now time.Time,
	ttl time.Duration) (int64, error) {
	var batch int64
	for i, text := range chunks {
		var inbox any
		if inboxID != 0 {
			inbox = inboxID
		}
		var id int64
		err := tx.QueryRow(`INSERT INTO mesh_message (batch, part, parts, origin, inbox_id, channel, text, state,
			created_at, deadline) VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?) RETURNING id`,
			batch, i+1, len(chunks), origin, inbox, channel, text, ts(now), ts(now.Add(ttl))).Scan(&id)
		if err != nil {
			return 0, err
		}
		if i == 0 {
			batch = id
			if _, err := tx.Exec(`UPDATE mesh_message SET batch = id WHERE id = ?`, id); err != nil {
				return 0, err
			}
		}
	}
	return batch, nil
}

// meshCounts summarises the mesh queue.
type meshCounts struct {
	Pending  int `json:"pending"`
	Unknown  int `json:"unknown"`
	Expired  int `json:"expired"`
	SentHour int `json:"sent_last_hour"`
}

func (st *store) meshCounts() (meshCounts, error) {
	var c meshCounts
	now := st.now()
	err := st.db.QueryRow(`SELECT
		count(*) FILTER (WHERE state IN ('pending', 'sending')),
		count(*) FILTER (WHERE state = 'unknown' AND created_at >= ?1),
		count(*) FILTER (WHERE state = 'expired' AND created_at >= ?1),
		count(*) FILTER (WHERE state = 'sent' AND sent_at > ?2)
		FROM mesh_message`, ts(now.Add(-24*time.Hour)), ts(now.Add(-time.Hour))).
		Scan(&c.Pending, &c.Unknown, &c.Expired, &c.SentHour)
	return c, err
}

// meshRight is a right to forward to a channel, of a contact or a group.
type meshRight struct {
	Target  string `json:"target"` // alias, or @group
	Kind    string `json:"kind"`   // contact or group
	Channel string `json:"channel"`
	Via     string `json:"via,omitempty"` // group giving the right to a contact
	Absent  bool   `json:"absent"`        // channel not on the node
}

// meshTarget resolves the alias of a contact or the name of a group (never a
// number): contact_id or group_id.
func meshTarget(q querier, name string) (contactID, groupID int64, label string, err error) {
	name = strings.TrimPrefix(name, "@")
	key := aliasKey(name)
	err = q.QueryRow(`SELECT id, alias FROM contact WHERE key = ?`, key).Scan(&contactID, &label)
	if err == nil {
		return contactID, 0, label, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, "", err
	}
	err = q.QueryRow(`SELECT id, name FROM contact_group WHERE key = ?`, key).Scan(&groupID, &label)
	if err == nil {
		return 0, groupID, "@" + label, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, "", err
	}
	return 0, 0, "", notFound(q, name, true, true)
}

// setMeshRight adds (allow) or removes a right; changed is false when it was
// already so.
func (st *store) setMeshRight(target, channel string, allow bool) (label string, changed bool, err error) {
	channel = meshKey(channel)
	if err := validMeshChannel(channel); err != nil {
		return "", false, err
	}
	_, err = st.change(func(tx *sql.Tx, rec func(event)) error {
		cid, gid, l, err := meshTarget(tx, target)
		if err != nil {
			return err
		}
		label = l
		var res sql.Result
		if allow {
			res, err = tx.Exec(`INSERT INTO mesh_right (contact_id, group_id, channel, created_at)
				VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, nullInt(cid), nullInt(gid), channel, ts(st.now()))
		} else {
			res, err = tx.Exec(`DELETE FROM mesh_right WHERE channel = ? AND
				(contact_id = ? OR group_id = ?)`, channel, nullInt(cid), nullInt(gid))
		}
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		changed = n > 0
		if changed {
			state := "allow"
			if !allow {
				state = "deny"
			}
			rec(event{Event: "mesh_rights_changed", State: state, Count: 1, Channel: channel})
		}
		return nil
	})
	return label, changed, err
}

// meshRights lists the rights: groups first, then contacts with their own
// and inherited rights; absent marks channels missing from the copy (when
// the copy is not empty).
func (st *store) meshRights() ([]meshRight, error) {
	rows, err := st.db.Query(`
		SELECT '@' || g.name, 'group', r.channel, '', g.key FROM mesh_right r JOIN contact_group g ON g.id = r.group_id
		UNION ALL
		SELECT c.alias, 'contact', r.channel, '', c.key FROM mesh_right r JOIN contact c ON c.id = r.contact_id
		UNION ALL
		SELECT c.alias, 'contact', r.channel, g.name, c.key FROM mesh_right r
			JOIN group_member m ON m.group_id = r.group_id
			JOIN contact c ON c.id = m.contact_id
			JOIN contact_group g ON g.id = r.group_id
		ORDER BY 2 DESC, 5, 3, 4`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []meshRight{}
	for rows.Next() {
		var r meshRight
		var key string
		if err := rows.Scan(&r.Target, &r.Kind, &r.Channel, &r.Via, &key); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	channels, err := st.meshChannels()
	if err != nil {
		return nil, err
	}
	if len(channels) > 0 {
		known := map[string]bool{}
		for _, c := range channels {
			known[c.Key] = true
		}
		for i := range list {
			list[i].Absent = !known[list[i].Channel]
		}
	}
	return list, nil
}

// meshAllowed tells whether a contact may forward to a channel, directly or
// through one of its groups.
func meshAllowed(q querier, contactID int64, channel string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT count(*) FROM (
		SELECT channel FROM mesh_right WHERE contact_id = ?1
		UNION
		SELECT r.channel FROM mesh_right r JOIN group_member m ON m.group_id = r.group_id WHERE m.contact_id = ?1
	) WHERE channel = ?2`, contactID, channel).Scan(&n)
	return n > 0, err
}

// meshRightsCount is the number of rights, to warn when there is none.
func (st *store) meshRightsCount() (int, error) {
	var n int
	err := st.db.QueryRow(`SELECT count(*) FROM mesh_right`).Scan(&n)
	return n, err
}

// lastMeshID is the id of the last chunk queued, 0 when none.
func (st *store) lastMeshID() (int64, error) {
	var id int64
	err := st.db.QueryRow(`SELECT coalesce(max(id), 0) FROM mesh_message`).Scan(&id)
	return id, err
}
