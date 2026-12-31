CREATE TABLE IF NOT EXISTS inodes (
  idx INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL,
  size INTEGER NOT NULL,
  permission TEXT NOT NULL,
  accessTime INTEGER NOT NULL,
  modifiedTime INTEGER NOT NULL,
  xattrs TEXT NOT NULL,
  namespace TEXT,
  version INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS directories ON inodes(idx) WHERE kind = 'dir';

CREATE TABLE IF NOT EXISTS multipart_uploads (
  inode INTEGER PRIMARY KEY,
  uploadId TEXT NOT NULL,
  parts TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
