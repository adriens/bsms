-- Un paquet Meshtastic reçu ou envoyé (vue fact_mesh) ; batch regroupe les
-- parties d'un même message.
SELECT
  mesh_key,
  CAST(at_utc AS TIMESTAMP) AS ts,
  CASE direction WHEN 'in' THEN 'reçu' ELSE 'envoyé' END AS direction,
  CASE mode WHEN 'direct' THEN 'direct' ELSE 'canal' END AS mode,
  channel, node, state, origin, cause, batch,
  TRY_CAST(acked AS INTEGER) = 1 AS acked,
  TRY_CAST(is_reply AS INTEGER) = 1 AS is_reply,
  TRY_CAST(attempts AS INTEGER) AS attempts
FROM sqlite_scan('{{ .env.bsms_db }}', 'fact_mesh')
