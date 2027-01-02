-- Un SMS reçu ou envoyé (vue fact_message), avec son correspondant.
-- Lu en direct dans la base bsms (bsms_db) : codes de la vue, libellés français.
WITH m AS (
  SELECT m.*, d.kind, d.name, d.organization, d.groups
  FROM sqlite_scan('{{ .env.bsms_db }}', 'fact_message') m LEFT JOIN sqlite_scan('{{ .env.bsms_db }}', 'dim_correspondent') d USING (correspondent_key)
), t AS (
  SELECT *, CAST(at_utc AS TIMESTAMP) AS ts,
    timezone('{{ .env.bsms_tz }}', CAST(at_utc AS TIMESTAMP) AT TIME ZONE 'UTC') AS local_ts
  FROM m
)
SELECT
  message_key,
  ts,
  CASE direction WHEN 'in' THEN 'reçu' ELSE 'envoyé' END AS direction,
  coalesce(name, correspondent_key) AS correspondent,
  CASE kind WHEN 'contact' THEN 'contact' WHEN 'alphanumeric' THEN 'service'
    WHEN 'short_code' THEN 'numéro court' ELSE 'inconnu' END AS kind,
  organization,
  CASE WHEN groups IS NOT NULL THEN string_split(groups, ', ') END AS groups,
  CASE state WHEN 'received' THEN 'reçu' WHEN 'sent' THEN 'envoyé' WHEN 'rejected' THEN 'rejeté'
    WHEN 'unknown' THEN 'inconnu' WHEN 'expired' THEN 'expiré' WHEN 'cancelled' THEN 'annulé'
    WHEN 'pending' THEN 'en attente' WHEN 'sending' THEN 'en cours' ELSE state END AS state,
  state IN ('sent', 'rejected', 'unknown', 'expired') AS finished,
  state = 'sent' AS sent_ok,
  CASE priority WHEN 'low' THEN 'basse' WHEN 'high' THEN 'haute' WHEN 'urgent' THEN 'urgente' END AS priority,
  CASE origin WHEN 'phone' THEN 'téléphone' WHEN 'replay' THEN 'rejeu' ELSE origin END AS origin,
  queue,
  group_name,
  encoding,
  cause,
  TRY_CAST(segments AS INTEGER) AS segments,
  TRY_CAST(attempts AS INTEGER) AS attempts,
  TRY_CAST(latency_s AS DOUBLE) AS latency_s,
  TRY_CAST(fetch_delay_s AS DOUBLE) AS fetch_delay_s,
  TRY_CAST(chars AS INTEGER) AS chars,
  coalesce(TRY_CAST(stop_request AS INTEGER), 0) = 1 AS stop_request,
  TRY_CAST(is_read AS INTEGER) = 1 AS is_read,
  isodow(local_ts) || ' ' || ['lun', 'mar', 'mer', 'jeu', 'ven', 'sam', 'dim'][isodow(local_ts)] AS weekday,
  lpad(CAST(hour(local_ts) AS VARCHAR), 2, '0') || ' h' AS hour
FROM t
