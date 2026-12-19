-- sqlc-only: describes tables created by tools, so that sqlc can type-check
-- queries. NEVER executed. goose creates sbs_meta.goose_db_version itself
-- (cmd/migrate uses goose.WithTableName("sbs_meta.goose_db_version")).
CREATE SCHEMA sbs_meta;
CREATE TABLE sbs_meta.goose_db_version (
  id         serial PRIMARY KEY,
  version_id bigint NOT NULL,
  is_applied boolean NOT NULL,
  tstamp     timestamp NOT NULL DEFAULT now()
);
