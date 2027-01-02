-- Un contact du carnet (vue dim_contact), y compris ceux jamais écrits.
SELECT
  contact_id,
  CAST(created_at_utc AS TIMESTAMP) AS ts,
  name, organization, title, language,
  CASE WHEN groups IS NOT NULL THEN string_split(groups, ', ') END AS groups,
  CAST(opt_out AS INTEGER) = 1 AS opt_out,
  CAST(has_email AS INTEGER) = 1 AS has_email,
  CAST(has_birthday AS INTEGER) = 1 AS has_birthday
FROM sqlite_scan('{{ .env.bsms_db }}', 'dim_contact')
