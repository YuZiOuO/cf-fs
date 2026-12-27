UPDATE inodes SET uid = 0, gid = 0, permission = CASE WHEN kind = 'dir' THEN 'rwxr-xr-x' ELSE 'rw-r-----' END;
