# Incident 2026-11-12

Service: orders-db
Down: 47 minutes, 22:05 to 22:52 UTC.
Cause: the disk filled with write-ahead log after a replica fell behind.
Fix: removed the stale replica slot and added a disk alert at 80%.
