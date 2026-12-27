CREATE TABLE sites (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, base TEXT NOT NULL UNIQUE,
 rev INTEGER NOT NULL DEFAULT 1, account TEXT NOT NULL DEFAULT '',
 catalog_rev INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE directories (
 site TEXT NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
 path TEXT NOT NULL, snapshot TEXT NOT NULL, updated TEXT NOT NULL, count INTEGER NOT NULL,
 PRIMARY KEY(site,path)
);
CREATE TABLE files (
 id TEXT PRIMARY KEY, site TEXT NOT NULL, parent TEXT NOT NULL, path TEXT NOT NULL,
 name TEXT NOT NULL, kind TEXT NOT NULL, size INTEGER, modified TEXT, rev INTEGER NOT NULL DEFAULT 1,
 snapshot TEXT NOT NULL, UNIQUE(site,path),
 FOREIGN KEY(site,parent) REFERENCES directories(site,path) ON DELETE CASCADE
);
CREATE INDEX files_directory ON files(site,parent,name);
INSERT INTO schema_migrations(version) VALUES (2);
PRAGMA user_version=2;
