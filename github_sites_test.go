package main

import (
	"encoding/json"
	"testing"
)

func TestProjectImport(t *testing.T) {
	var rows []projectSite
	if json.Unmarshal(githubSites, &rows) != nil || len(rows) < 300 {
		t.Fatal("bad pack")
	}
	s := &Store{}
	ids := map[string]int{}
	for _, p := range rows {
		if ids[p.Category] == 0 {
			ids[p.Category] = len(ids) + 1
			s.data.Categories = append(s.data.Categories, Category{ID: ids[p.Category], Name: p.Category})
		}
	}
	s.data.Trash = []Site{{ID: 7000, URL: rows[0].URL}}
	s.data.Sites = []Site{{ID: 1, URL: rows[1].URL, Name: "保留"}}
	for i := 0; i < 2; i++ {
		msg, e := s.importProjects()
		if e != nil || len(s.data.Sites) != len(rows)-1 || s.data.Sites[0].Name != "保留" || s.data.Sites[1].ID != 7001 {
			t.Fatal(msg, e)
		}
	}
}

func TestProjectSQLiteReload(t *testing.T) {
	path := t.TempDir() + "/store.json"
	db, err := openStorage(path, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	before := len(db.data.Sites)
	if _, err = db.importProjects(); err != nil {
		t.Fatal(err)
	}
	after := len(db.data.Sites)
	if after <= before {
		t.Fatal("no import")
	}
	if err = db.closeStorage(); err != nil {
		t.Fatal(err)
	}
	db, err = openStorage(path, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer db.closeStorage()
	if len(db.data.Sites) != after {
		t.Fatal("lost changes")
	}
}
