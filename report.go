package main

// reportMigration adds the reporting views (migration 12): a star schema
// over the tables, read-only, for DuckDB, Rill, Metabase or Datasette. The
// facts are fact_message (one SMS received or sent), fact_event (one journal
// entry), fact_network (one phone reading) and fact_mesh (one Meshtastic
// packet; batch groups the parts of a message); the dimensions are
// dim_correspondent, bridge_group (a correspondent in a contact group),
// dim_contact, dim_group, dim_queue, dim_mesh_node, dim_mesh_channel,
// dim_mesh_trust (the nodes allowed to command bsms) and bridge_mesh_right
// (who may use a mesh channel). No message text, key or phone address leaves the
// tables: only the text length. Times are UTC, "2006-01-02 15:04:05"; codes are the ones of the
// JSON output. A later change is a new migration that drops and recreates
// the view; so is any later migration that drops or renames a column they
// read, since SQLite refuses it while the views exist.
const reportMigration = `
CREATE VIEW dim_correspondent AS
WITH n AS (
	SELECT coalesce(number, sender) AS num FROM inbox
	UNION SELECT number FROM sms
)
SELECT n.num AS correspondent_key,
	CASE WHEN c.id IS NOT NULL THEN 'contact'
		WHEN n.num GLOB '*[^0-9+]*' THEN 'alphanumeric'
		WHEN length(replace(n.num, '+', '')) <= 6 THEN 'short_code'
		ELSE 'unknown' END AS kind,
	CASE WHEN c.id IS NOT NULL THEN coalesce(nullif(c.display_name, ''), c.alias)
		WHEN n.num GLOB '*[^0-9+]*' THEN n.num END AS name,
	c.id AS contact_id, c.alias, nullif(c.organization, '') AS organization, nullif(c.language, '') AS language,
	coalesce(c.sms_opt_out, 0) AS opt_out,
	(SELECT group_concat(name, ', ') FROM (SELECT g.name FROM group_member m JOIN contact_group g ON g.id = m.group_id
		WHERE m.contact_id = c.id ORDER BY g.name)) AS groups
FROM n LEFT JOIN contact c ON c.number = n.num;

CREATE VIEW bridge_group AS
SELECT c.number AS correspondent_key, g.name AS group_name
FROM group_member m JOIN contact c ON c.id = m.contact_id JOIN contact_group g ON g.id = m.group_id;

CREATE VIEW fact_message AS
SELECT 'in-' || id AS message_key, 'in' AS direction, datetime(received_at) AS at_utc,
	coalesce(number, sender) AS correspondent_key, 'received' AS state, NULL AS priority, NULL AS encoding,
	NULL AS segments, NULL AS attempts, NULL AS latency_s,
	round((julianday(fetched_at) - julianday(received_at)) * 86400, 3) AS fetch_delay_s,
	length(text) AS chars, stop_request, stop_applied_at IS NOT NULL AS stop_applied,
	read_at IS NOT NULL AS is_read, 'phone' AS origin, NULL AS queue, NULL AS group_name,
	NULL AS cause, NULL AS ignore_opt_out, NULL AS replayed
FROM inbox
UNION ALL
SELECT 'out-' || id, 'out', datetime(coalesce(finished_at, enqueued_at)), number, state,
	CASE priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END, encoding, segments, attempts,
	round((julianday(finished_at) - julianday(enqueued_at)) * 86400, 3), NULL, length(text), 0, 0, NULL,
	CASE WHEN replay_of IS NOT NULL THEN 'replay' WHEN mesh_rx_id IS NOT NULL THEN 'mesh'
		WHEN message_id IS NOT NULL THEN 'api' ELSE 'cli' END,
	queue, group_name, nullif(last_error, ''), ignore_opt_out, replayed_as IS NOT NULL
FROM sms;

CREATE VIEW fact_event AS
SELECT seq, datetime("at") AS at_utc, source, name, level, queue, state, priority, cause, channel, node,
	coalesce(count, 1) AS items, retry_in, sms_id, inbox_id
FROM event;

CREATE VIEW fact_network AS
SELECT seq, datetime("at") AS at_utc, name,
	json_extract(network, '$.signal') AS signal, json_extract(network, '$.battery') AS battery,
	json_extract(network, '$.service') AS service, json_extract(network, '$.roaming') AS roaming,
	json_extract(network, '$.operator') AS operator
FROM event WHERE network IS NOT NULL;

CREATE VIEW fact_mesh AS
SELECT 'in-' || r.id AS mesh_key, 'in' AS direction, datetime(r.received_at) AS at_utc,
	CASE r.pki WHEN 1 THEN 'direct' ELSE 'channel' END AS mode, NULL AS channel,
	coalesce(n.long_name, printf('!%08x', r.node)) AS node, r.result AS state, 'rx' AS origin,
	r.ack = 'done' AS acked, r.batch, NULL AS part, NULL AS parts, r.reply_id IS NOT NULL AS is_reply,
	nullif(r.cause, '') AS cause, NULL AS attempts, r.sms_id
FROM mesh_rx r LEFT JOIN mesh_node n ON n.num = r.node
UNION ALL
SELECT 'out-' || m.id, 'out', datetime(coalesce(m.sent_at, m.created_at)),
	CASE WHEN m.dest IS NOT NULL THEN 'direct' ELSE 'channel' END, m.channel,
	CASE WHEN m.dest IS NOT NULL THEN coalesce(n.long_name, printf('!%08x', m.dest)) END, m.state, m.origin,
	0, m.batch, m.part, m.parts, m.reply_to IS NOT NULL, nullif(m.cause, ''), m.attempts, NULL
FROM mesh_message m LEFT JOIN mesh_node n ON n.num = m.dest;

CREATE VIEW dim_contact AS
SELECT c.id AS contact_id, c.alias, coalesce(nullif(c.display_name, ''), c.alias) AS name,
	nullif(c.organization, '') AS organization, nullif(c.title, '') AS title, nullif(c.language, '') AS language,
	c.sms_opt_out AS opt_out, datetime(c.sms_opt_out_at) AS opt_out_at_utc,
	nullif(c.email, '') IS NOT NULL AS has_email, nullif(c.birthday, '') IS NOT NULL AS has_birthday,
	datetime(c.created_at) AS created_at_utc,
	(SELECT group_concat(name, ', ') FROM (SELECT g.name FROM group_member m JOIN contact_group g ON g.id = m.group_id
		WHERE m.contact_id = c.id ORDER BY g.name)) AS groups
FROM contact c;

CREATE VIEW dim_group AS
SELECT g.name AS group_name, nullif(g.description, '') IS NOT NULL AS has_description,
	(SELECT count(*) FROM group_member m WHERE m.group_id = g.id) AS members,
	(SELECT count(*) FROM group_member m JOIN contact c ON c.id = m.contact_id
		WHERE m.group_id = g.id AND c.sms_opt_out) AS opted_out,
	datetime(g.created_at) AS created_at_utc
FROM contact_group g;

CREATE VIEW dim_queue AS
SELECT name AS queue, datetime(created_at) AS created_at_utc FROM queue;

CREATE VIEW dim_mesh_node AS
SELECT printf('!%08x', n.num) AS node_id, coalesce(n.long_name, printf('!%08x', n.num)) AS node,
	n.short_name, n.public_key IS NOT NULL AS has_key, datetime(n.seen_at) AS seen_at_utc,
	EXISTS (SELECT 1 FROM mesh_trust t WHERE t.num = n.num) AS trusted
FROM mesh_node n;

CREATE VIEW dim_mesh_channel AS
SELECT idx, name, role, datetime(seen_at) AS seen_at_utc FROM mesh_channel;

CREATE VIEW dim_mesh_trust AS
SELECT printf('!%08x', t.num) AS node_id, coalesce(nullif(t.name, ''), n.long_name, printf('!%08x', t.num)) AS node,
	n.num IS NOT NULL AS seen, datetime(t.created_at) AS created_at_utc
FROM mesh_trust t LEFT JOIN mesh_node n ON n.num = t.num;

CREATE VIEW bridge_mesh_right AS
SELECT r.channel, CASE WHEN r.contact_id IS NOT NULL THEN 'contact' ELSE 'group' END AS target_kind,
	coalesce(coalesce(nullif(c.display_name, ''), c.alias), g.name) AS target, datetime(r.created_at) AS created_at_utc
FROM mesh_right r LEFT JOIN contact c ON c.id = r.contact_id LEFT JOIN contact_group g ON g.id = r.group_id;
`

// aggMigration (migration 13) gives fact_message the times an SMS entered and
// left its queue, and adds the minute aggregates of the dashboard:
// agg_message_minute (SMS finished or received, by minute, direction, state,
// queue, priority and origin) and agg_queue_minute (SMS entering and leaving
// each queue, by minute; the depth at T is the sum of enqueued - finished
// before T). Each branch groups the table on the very expression of its index,
// so a period is read by index, never by scanning sms or inbox.
const aggMigration = `
DROP VIEW fact_message;
CREATE VIEW fact_message AS
SELECT 'in-' || id AS message_key, 'in' AS direction, datetime(received_at) AS at_utc,
	coalesce(number, sender) AS correspondent_key, 'received' AS state, NULL AS priority, NULL AS encoding,
	NULL AS segments, NULL AS attempts, NULL AS latency_s,
	round((julianday(fetched_at) - julianday(received_at)) * 86400, 3) AS fetch_delay_s,
	length(text) AS chars, stop_request, stop_applied_at IS NOT NULL AS stop_applied,
	read_at IS NOT NULL AS is_read, 'phone' AS origin, NULL AS queue, NULL AS group_name,
	NULL AS cause, NULL AS ignore_opt_out, NULL AS replayed, NULL AS enqueued_utc, NULL AS finished_utc
FROM inbox
UNION ALL
SELECT 'out-' || id, 'out', datetime(coalesce(finished_at, enqueued_at)), number, state,
	CASE priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END, encoding, segments, attempts,
	round((julianday(finished_at) - julianday(enqueued_at)) * 86400, 3), NULL, length(text), 0, 0, NULL,
	CASE WHEN replay_of IS NOT NULL THEN 'replay' WHEN mesh_rx_id IS NOT NULL THEN 'mesh'
		WHEN message_id IS NOT NULL THEN 'api' ELSE 'cli' END,
	queue, group_name, nullif(last_error, ''), ignore_opt_out, replayed_as IS NOT NULL,
	datetime(enqueued_at), datetime(finished_at)
FROM sms;

CREATE INDEX sms_minute ON sms (strftime('%Y-%m-%dT%H:%M:00Z', coalesce(finished_at, enqueued_at)));
CREATE INDEX sms_enqueued_minute ON sms (queue, strftime('%Y-%m-%dT%H:%M:00Z', enqueued_at));
CREATE INDEX sms_finished_minute ON sms (queue, strftime('%Y-%m-%dT%H:%M:00Z', finished_at)) WHERE finished_at IS NOT NULL;
CREATE INDEX inbox_minute ON inbox (strftime('%Y-%m-%dT%H:%M:00Z', received_at));
CREATE INDEX sms_at ON sms (datetime(coalesce(finished_at, enqueued_at)));
CREATE INDEX inbox_at ON inbox (datetime(received_at));

CREATE VIEW agg_message_minute AS
SELECT strftime('%Y-%m-%dT%H:%M:00Z', coalesce(finished_at, enqueued_at)) AS minute_utc, 'out' AS direction, state,
	queue, CASE priority WHEN 0 THEN 'low' WHEN 1 THEN 'high' ELSE 'urgent' END AS priority,
	CASE WHEN replay_of IS NOT NULL THEN 'replay' WHEN mesh_rx_id IS NOT NULL THEN 'mesh'
		WHEN message_id IS NOT NULL THEN 'api' ELSE 'cli' END AS origin,
	count(*) AS messages, sum(segments) AS segments,
	sum(round((julianday(finished_at) - julianday(enqueued_at)) * 86400, 3)) AS latency_s_sum
FROM sms GROUP BY 1, 3, 4, 5, 6
UNION ALL
SELECT strftime('%Y-%m-%dT%H:%M:00Z', received_at), 'in', 'received', NULL, NULL, 'phone', count(*), NULL, NULL
FROM inbox GROUP BY 1;

CREATE VIEW agg_queue_minute AS
SELECT strftime('%Y-%m-%dT%H:%M:00Z', enqueued_at) AS minute_utc, queue, count(*) AS enqueued, 0 AS finished
FROM sms GROUP BY 2, 1
UNION ALL
SELECT strftime('%Y-%m-%dT%H:%M:00Z', finished_at), queue, 0, count(*)
FROM sms WHERE finished_at IS NOT NULL GROUP BY 2, 1;
`
