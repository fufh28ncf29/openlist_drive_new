CREATE TABLE records (
 bucket TEXT NOT NULL, id TEXT NOT NULL, body BLOB NOT NULL,
 PRIMARY KEY(bucket,id)
) WITHOUT ROWID;
INSERT INTO schema_migrations(version) VALUES (3);
PRAGMA user_version=3;
