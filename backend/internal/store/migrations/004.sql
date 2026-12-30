ALTER TABLE directories ADD COLUMN complete INTEGER NOT NULL DEFAULT 1;
CREATE INDEX IF NOT EXISTS files_parent_kind_name ON files(site,parent,kind,name COLLATE NOCASE,path);
CREATE INDEX IF NOT EXISTS files_parent_modified ON files(site,parent,modified,path);
CREATE INDEX IF NOT EXISTS files_parent_size ON files(site,parent,size,path);
CREATE INDEX IF NOT EXISTS files_parent_snapshot ON files(site,parent,snapshot);
INSERT INTO schema_migrations(version) VALUES (4);
PRAGMA user_version=4;
