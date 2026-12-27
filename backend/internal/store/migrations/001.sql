CREATE TABLE schema_migrations (
  version INTEGER PRIMARY KEY,
  applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE settings (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  rev INTEGER NOT NULL CHECK (rev > 0),
  default_site TEXT,
  parallel INTEGER NOT NULL CHECK (parallel BETWEEN 1 AND 128),
  cache_bytes TEXT NOT NULL,
  log_level TEXT NOT NULL CHECK (log_level IN ('error','warn','info','debug'))
);
INSERT INTO settings VALUES (1, 1, NULL, 4, '536870912', 'info');
INSERT INTO schema_migrations(version) VALUES (1);
PRAGMA user_version=1;
