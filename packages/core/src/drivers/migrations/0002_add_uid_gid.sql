ALTER TABLE inodes ADD COLUMN uid INTEGER NOT NULL DEFAULT 0;
ALTER TABLE inodes ADD COLUMN gid INTEGER NOT NULL DEFAULT 0;
UPDATE inodes SET permission = substr(permission, 1, 6) || CASE WHEN kind = 'dir' THEN '--x' ELSE '---' END;
