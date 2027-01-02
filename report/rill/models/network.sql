-- Un relevé du téléphone (signal, batterie, service), vue fact_network.
SELECT
  seq, CAST(at_utc AS TIMESTAMP) AS ts, name, operator,
  TRY_CAST(signal AS INTEGER) AS signal,
  TRY_CAST(battery AS INTEGER) AS battery,
  TRY_CAST(service AS INTEGER) = 1 AS service,
  TRY_CAST(roaming AS INTEGER) = 1 AS roaming
FROM sqlite_scan('{{ .env.bsms_db }}', 'fact_network')
