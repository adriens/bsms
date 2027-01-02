-- Une entrée du journal d'événements de bsms (les logs), vue fact_event.
WITH t AS (
  SELECT *, CAST(at_utc AS TIMESTAMP) AS ts,
    timezone('{{ .env.bsms_tz }}', CAST(at_utc AS TIMESTAMP) AT TIME ZONE 'UTC') AS local_ts
  FROM sqlite_scan('{{ .env.bsms_db }}', 'fact_event')
)
SELECT
  seq, ts, source, name, level, queue, state, priority, cause, channel, node, retry_in,
  CAST(items AS INTEGER) AS items,
  sms_id IS NOT NULL AS about_sms,
  isodow(local_ts) || ' ' || ['lun', 'mar', 'mer', 'jeu', 'ven', 'sam', 'dim'][isodow(local_ts)] AS weekday,
  lpad(CAST(hour(local_ts) AS VARCHAR), 2, '0') || ' h' AS hour
FROM t
