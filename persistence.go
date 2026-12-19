package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

type sqliteStore struct {
	db        *sql.DB
	positions map[int]int
	rows      map[int][]byte
}

func openStorage(path, mode string) (*Store, error) {
	if mode == "json" {
		return NewStore(path)
	}
	if mode != "sqlite" || path == "" {
		return nil, errors.New("storage 应为 sqlite 或 json")
	}
	dbpath := strings.TrimSuffix(path, ".json") + ".sqlite"
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return nil, e
	}
	_, stat := os.Stat(dbpath)
	if stat != nil && !os.IsNotExist(stat) {
		return nil, stat
	}
	original := dbpath
	if os.IsNotExist(stat) {
		tmp, e := os.CreateTemp(filepath.Dir(path), "migration-*.tmp")
		if e != nil {
			return nil, e
		}
		dbpath = tmp.Name()
		tmp.Close()
		defer os.Remove(dbpath)
	}
	db, e := sql.Open("sqlite3", dbpath)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	success := false
	defer func() {
		if !success {
			db.Close()
		}
	}()
	if _, e = db.Exec("PRAGMA busy_timeout=5000"); e != nil {
		return nil, e
	}
	if e = os.Chmod(dbpath, 0600); e != nil {
		return nil, e
	}
	backend := &sqliteStore{db: db, positions: map[int]int{}, rows: map[int][]byte{}}
	s := &Store{filePath: path, backend: backend}
	if os.IsNotExist(stat) {
		raw, readErr := os.ReadFile(path)
		if readErr == nil {
			if e = json.Unmarshal(raw, &s.data); e != nil {
				return nil, e
			}
		} else if os.IsNotExist(readErr) {
			s.data = defaultSeedData()
		} else {
			return nil, readErr
		}
		s.migrateDefaultsLocked()
		initPass := s.initAdminPass
		if e = s.persistSQLite(true, false); e != nil {
			return nil, e
		}
		if e = db.Close(); e != nil {
			return nil, e
		}
		if _, err := os.Stat(original); !os.IsNotExist(err) {
			return nil, errors.New("目标数据库已存在，已停止迁移")
		}
		if e = os.Rename(dbpath, original); e != nil {
			return nil, e
		}
		reopened, err := openStorage(path, mode)
		if err != nil {
			return nil, err
		}
		reopened.initAdminPass = initPass
		return reopened, nil
	} else {
		if e = s.readSQLite(); e != nil {
			return nil, fmt.Errorf("SQLite 读取失败，已停止以保护数据，请检查 %s: %w", dbpath, e)
		}
		if s.migrateDefaultsLocked() {
			if e = s.saveLocked(); e != nil {
				return nil, e
			}
		}
	}
	success = true
	return s, nil
}
func (s *Store) readSQLite() error {
	var raw []byte
	if err := s.backend.db.QueryRow("SELECT doc FROM state WHERE id=1").Scan(&raw); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return err
	}
	rows, e := s.backend.db.Query("SELECT id,doc FROM sites ORDER BY pos")
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var b []byte
		var st Site
		if e = rows.Scan(&id, &b); e != nil {
			return e
		}
		if e = json.Unmarshal(b, &st); e != nil || st.ID != id {
			return fmt.Errorf("无效站点记录 %d", id)
		}
		s.backend.rows[id] = b
		s.backend.positions[id] = len(s.data.Sites)
		s.data.Sites = append(s.data.Sites, st)
	}
	return rows.Err()
}
func (s *Store) persistSQLite(create, partial bool) error {
	b := s.backend
	tx, e := b.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if create {
		for _, q := range []string{"CREATE TABLE state(id INTEGER PRIMARY KEY,doc BLOB NOT NULL)", "CREATE TABLE sites(id INTEGER PRIMARY KEY,pos INTEGER NOT NULL,doc BLOB NOT NULL)", "CREATE INDEX site_position ON sites(pos)"} {
			if _, e = tx.Exec(q); e != nil {
				return e
			}
		}
	}
	core := s.data
	core.Sites = nil
	raw, e := json.Marshal(core)
	if e != nil {
		return e
	}
	if _, e = tx.Exec("REPLACE INTO state(id,doc) VALUES(1,?)", raw); e != nil {
		return e
	}
	stmt, e := tx.Prepare("REPLACE INTO sites(id,pos,doc) VALUES(?,?,?)")
	if e != nil {
		return e
	}
	defer stmt.Close()
	// 点击、统计、到期移除不会改变站点在底层切片中的位置。
	if partial {
		changes := map[int][]byte{}
		for id := range s.changedSites {
			pos, ok := b.positions[id]
			if !ok || pos >= len(s.data.Sites) || s.data.Sites[pos].ID != id {
				return errors.New("站点位置不同步，无法写入统计")
			}
			data, err := json.Marshal(s.data.Sites[pos])
			if err != nil {
				return err
			}
			if _, err = stmt.Exec(id, pos, data); err != nil {
				return err
			}
			changes[id] = data
		}
		if e = tx.Commit(); e != nil {
			return e
		}
		for id, data := range changes {
			b.rows[id] = data
		}
		s.changedSites = nil
		s.dirty = false
		return nil
	}
	next := make(map[int][]byte, len(s.data.Sites))
	for pos, st := range s.data.Sites {
		if _, ok := next[st.ID]; ok {
			return fmt.Errorf("重复站点编号 %d", st.ID)
		}
		data, e := json.Marshal(st)
		if e != nil {
			return e
		}
		if !bytes.Equal(data, b.rows[st.ID]) || b.positions[st.ID] != pos {
			if _, e = stmt.Exec(st.ID, pos, data); e != nil {
				return e
			}
		}
		next[st.ID] = data
	}
	for id := range b.rows {
		if _, ok := next[id]; !ok {
			if _, e = tx.Exec("DELETE FROM sites WHERE id=?", id); e != nil {
				return e
			}
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	s.changedSites = nil
	s.dirty = false
	b.rows = next
	b.positions = map[int]int{}
	for i, st := range s.data.Sites {
		b.positions[st.ID] = i
	}
	return nil
}
func (s *Store) exportJSON(path string) error {
	raw, e := json.MarshalIndent(s.data, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(raw); e != nil {
		f.Close()
		return e
	}
	return f.Close()
}
func (s *Store) closeStorage() error {
	if e := s.flush(); e != nil {
		return e
	}
	if s.backend != nil {
		return s.backend.db.Close()
	}
	return nil
}

func (s *Store) markSite(id int) {
	if s.changedSites == nil {
		s.changedSites = map[int]bool{}
	}
	s.changedSites[id] = true
	s.dirty = true
}
