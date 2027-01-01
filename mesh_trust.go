package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"
)

// The trusted nodes (027, research.md R11): the devices of the user, known
// by their public key. Only bsms mesh trust and untrust write them.

// meshNodeID is how a node is shown: !%08x, as in the Meshtastic app.
func meshNodeID(num uint32) string { return fmt.Sprintf("!%08x", num) }

// meshFingerprint is a public key as the app shows it: base64, 44 chars.
func meshFingerprint(key []byte) string { return base64.StdEncoding.EncodeToString(key) }

// meshKeyPrefix is the start of the fingerprint, enough to compare by eye.
func meshKeyPrefix(key []byte) string {
	fp := meshFingerprint(key)
	return fp[:min(8, len(fp))]
}

// meshNode is a node of the NodeDB of the node of bsms (table mesh_node).
type meshNode struct {
	Num       uint32
	LongName  string
	ShortName string
	PublicKey []byte // nil for a firmware without keys
	SeenAt    instant
}

// nodeKey is the key stored: 32 bytes, or NULL.
func nodeKey(key []byte) any {
	if len(key) != 32 {
		return nil
	}
	return key
}

// replaceMeshNodes replaces the copy of the NodeDB read by a session,
// without the node of bsms itself.
func replaceMeshNodes(tx *sql.Tx, own uint32, list []meshNodeInfo, now time.Time) error {
	if _, err := tx.Exec(`DELETE FROM mesh_node`); err != nil {
		return err
	}
	for _, n := range list {
		if err := upsertMeshNode(tx, own, n, now); err != nil {
			return err
		}
	}
	return nil
}

// upsertMeshNode records a node_info received during a session.
func upsertMeshNode(tx *sql.Tx, own uint32, n meshNodeInfo, now time.Time) error {
	if n.Num == own || n.Num == 0 || n.Num == meshBroadcast {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO mesh_node (num, long_name, short_name, public_key, seen_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (num) DO UPDATE SET long_name = excluded.long_name, short_name = excluded.short_name,
			public_key = excluded.public_key, seen_at = excluded.seen_at`,
		n.Num, n.LongName, n.ShortName, nodeKey(n.PublicKey), ts(now))
	return err
}

func scanMeshNode(row scanner) (meshNode, error) {
	var (
		n    meshNode
		seen string
	)
	if err := row.Scan(&n.Num, &n.LongName, &n.ShortName, &n.PublicKey, &seen); err != nil {
		return n, err
	}
	var err error
	n.SeenAt, err = parseTS(seen)
	return n, err
}

// meshNodes returns the copy of the NodeDB, by number.
func (st *store) meshNodes() ([]meshNode, error) {
	rows, err := st.db.Query(`SELECT num, long_name, short_name, public_key, seen_at FROM mesh_node ORDER BY num`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []meshNode{}
	for rows.Next() {
		n, err := scanMeshNode(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	return list, rows.Err()
}

// meshTrustedNode is a trusted node (table mesh_trust), with what the
// NodeDB says of it now.
type meshTrustedNode struct {
	Num       uint32
	Name      string
	PublicKey []byte
	Created   instant
	// KeyChanged: the node announces another key than the trusted one, or
	// none; its messages are rejected until trusted again.
	KeyChanged bool
	LastSeen   *instant // nil when gone from the NodeDB
}

// meshTrusted returns the trusted nodes, by number.
func (st *store) meshTrusted() ([]meshTrustedNode, error) {
	return queryMeshTrusted(st.db, ``)
}

// meshTrustedKey returns the key of a trusted node; ok is false when the
// node is not trusted.
func meshTrustedKey(q querier, num uint32) (key []byte, ok bool, err error) {
	list, err := queryMeshTrusted(q, `WHERE t.num = ?`, num)
	if err != nil || len(list) == 0 {
		return nil, false, err
	}
	return list[0].PublicKey, true, nil
}

func queryMeshTrusted(q querier, where string, args ...any) ([]meshTrustedNode, error) {
	rows, err := q.Query(`SELECT t.num, t.name, t.public_key, t.created_at, n.num IS NOT NULL, n.public_key, n.seen_at
		FROM mesh_trust t LEFT JOIN mesh_node n ON n.num = t.num `+where+` ORDER BY t.num`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []meshTrustedNode{}
	for rows.Next() {
		var (
			t       meshTrustedNode
			created string
			seen    sql.NullString
			inDB    bool
			nodeKey []byte
		)
		if err := rows.Scan(&t.Num, &t.Name, &t.PublicKey, &created, &inDB, &nodeKey, &seen); err != nil {
			return nil, err
		}
		if t.Created, err = parseTS(created); err != nil {
			return nil, err
		}
		if seen.Valid {
			at, err := parseTS(seen.String)
			if err != nil {
				return nil, err
			}
			t.LastSeen = &at
		}
		t.KeyChanged = inDB && !bytes.Equal(nodeKey, t.PublicKey)
		list = append(list, t)
	}
	return list, rows.Err()
}

// meshTrustResult tells what bsms mesh trust did: Added a new node,
// Replaced the key of a trusted one (OldKey), or nothing.
type meshTrustResult struct {
	Node     meshTrustedNode
	Added    bool
	Replaced bool
	OldKey   []byte
}

// meshTrust trusts num with the key the NodeDB holds for it; own is the
// node of bsms, 0 when unknown.
func (st *store) meshTrust(num, own uint32) (meshTrustResult, error) {
	var r meshTrustResult
	id := meshNodeID(num)
	if num == own && own != 0 {
		return r, usagef("%s est le nœud de bsms : déclare le nœud de ton téléphone ou de ta radio", id)
	}
	_, err := st.change(func(tx *sql.Tx, rec func(event)) error {
		n, err := scanMeshNode(tx.QueryRow(`SELECT num, long_name, short_name, public_key, seen_at FROM mesh_node
			WHERE num = ?`, num))
		if errors.Is(err, sql.ErrNoRows) {
			return usagef("nœud %s inconnu du nœud de bsms ; attends qu'il s'annonce, ou envoie-lui un message depuis l'appli", id)
		}
		if err != nil {
			return err
		}
		if len(n.PublicKey) != 32 {
			return usagef("le nœud %s n'a pas de clé publique (firmware < 2.5) : mets-le à jour pour recevoir en direct", id)
		}
		old, trusted, err := meshTrustedKey(tx, num)
		if err != nil {
			return err
		}
		switch {
		case trusted && bytes.Equal(old, n.PublicKey):
		case trusted:
			r.Replaced, r.OldKey = true, old
			if _, err := tx.Exec(`UPDATE mesh_trust SET public_key = ?, name = ? WHERE num = ?`,
				n.PublicKey, n.LongName, num); err != nil {
				return err
			}
		default:
			r.Added = true
			if _, err := tx.Exec(`INSERT INTO mesh_trust (num, name, public_key, created_at) VALUES (?, ?, ?, ?)`,
				num, n.LongName, n.PublicKey, ts(st.now())); err != nil {
				return err
			}
		}
		if r.Added || r.Replaced {
			rec(event{Event: "mesh_trusted", Node: id})
		}
		list, err := queryMeshTrusted(tx, `WHERE t.num = ?`, num)
		if err != nil {
			return err
		}
		r.Node = list[0]
		return nil
	})
	return r, err
}

// meshUntrust removes a trusted node and cancels the chunks waiting for
// it; removed is false when it was not trusted.
func (st *store) meshUntrust(num uint32) (removed bool, err error) {
	id := meshNodeID(num)
	_, err = st.change(func(tx *sql.Tx, rec func(event)) error {
		res, err := tx.Exec(`DELETE FROM mesh_trust WHERE num = ?`, num)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		removed = true
		rec(event{Event: "mesh_untrusted", Node: id})
		_, err = meshCancelDest(tx, rec, num)
		return err
	})
	return removed, err
}

// meshCancelDest cancels the chunks waiting for a node no longer trusted.
func meshCancelDest(tx *sql.Tx, rec func(event), num uint32) (int, error) {
	const cause = "nœud retiré de la confiance"
	res, err := tx.Exec(`UPDATE mesh_message SET state = 'cancelled', cause = ?
		WHERE dest = ? AND state = 'pending'`, cause, num)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		rec(event{Event: "mesh_cancelled", Count: int(n), Channel: meshDirect, Node: meshNodeID(num), Cause: cause})
	}
	return int(n), nil
}
