package sqlboundlimit

func badQueries() []string {
	return []string{
		"SELECT * FROM items ORDER BY id LIMIT ?",   // want `SQL LIMIT \? uses a bare bound parameter`
		`SELECT id FROM events limit ? OFFSET ?`,    // want `SQL LIMIT \? uses a bare bound parameter`
		"DELETE FROM logs WHERE age > ? LIMIT   ?1", // want `SQL LIMIT \? uses a bare bound parameter`
	}
}

func goodQueries() []string {
	return []string{
		"SELECT * FROM items ORDER BY id LIMIT +?",
		"SELECT id FROM events limit +? OFFSET ?",
		"SELECT * FROM items LIMIT 50",
		"no_limit ? is not a SQL LIMIT clause",
		//portlint:allow sqlboundlimit intentional benchmark query comparing planner behavior
		"SELECT * FROM items LIMIT ?",
	}
}
