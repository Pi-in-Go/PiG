### Added

- Go applications can inspect a current Durable SQLite database with `sqlite.OpenReadOnly`. Pass a connection opened with `node.NodeSqliteReadOnly` and the writer's table prefix. The view reads committed history without migrating the database or checkpointing a live writer's log. It rejects incompatible schemas and write operations.
