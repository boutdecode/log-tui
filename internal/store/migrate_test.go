package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/kevin/log-tui/internal/parse"
	"github.com/kevin/log-tui/internal/query"
)

func TestMigrateAddsFileColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE entries (id INTEGER PRIMARY KEY, provider TEXT NOT NULL, ts INTEGER NOT NULL,
		level TEXT NOT NULL DEFAULT '', msg TEXT NOT NULL, raw TEXT NOT NULL, fields TEXT);
		INSERT INTO entries(provider, ts, msg, raw) VALUES ('api', 1, 'old', 'old')`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	for range 2 { // la migration est idempotente
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Insert("api", []parse.Entry{{TS: time.Now(), Msg: "new", Raw: "new", File: "/a.log"}}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Count(query.Query{Provider: "api"}); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	rows, err := s.Search(query.Query{Provider: "api", File: "/a.log"}, 10)
	if err != nil || len(rows) != 1 || rows[0].Msg != "new" {
		t.Fatal(rows, err)
	}
}
