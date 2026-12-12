package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSQLiteMigrationAndClicks(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "store.json")
	src, err := NewStore(file)
	if err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(file)
	db, err := openStorage(file, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if len(src.data.Sites) != len(db.data.Sites) || !reflect.DeepEqual(src.data.Categories, db.data.Categories) {
		t.Fatal("迁移差异")
	}
	first := db.data.Sites[0]
	_, _, err = db.RecordSiteClick(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !db.dirty {
		t.Fatal("点击没有排队")
	}
	if e := db.closeStorage(); e != nil {
		t.Fatal(e)
	}
	next, e := openStorage(file, "sqlite")
	if e != nil {
		t.Fatal(e)
	}
	defer next.closeStorage()
	if next.data.Sites[0].TotalClicks != first.TotalClicks+1 {
		t.Fatal("重启丢失点击")
	}
	raw, _ := os.ReadFile(file)
	if !bytes.Equal(original, raw) {
		t.Fatal("源文件变动")
	}
	out := filepath.Join(dir, "rollback.json")
	if e = next.exportJSON(out); e != nil {
		t.Fatal(e)
	}
	raw, _ = os.ReadFile(out)
	var copy StoreData
	if e = json.Unmarshal(raw, &copy); e != nil || len(copy.Sites) != len(src.data.Sites) {
		t.Fatal("导出不完整")
	}
	if next.exportJSON(file) == nil {
		t.Fatal("禁止覆盖已有备份")
	}
	page, count := next.sitePage(0, "", "", 2, 80)
	if len(page) != 80 || count != len(src.data.Sites) {
		t.Fatal("分页")
	}
	if site := next.SitesByCategory(0, first.URL); len(site) == 0 {
		t.Fatal("搜索")
	}
}
func TestHomeCacheInvalidation(t *testing.T) {
	app, s, h := newTestApp(t)
	get := func() string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		return w.Body.String()
	}
	a := get()
	if len(app.home.body) == 0 || a != get() {
		t.Fatal("缓存未命中")
	}
	s.mu.Lock()
	s.data.Settings.SiteTitle = "运营中心首页更新"
	e := s.saveLocked()
	s.mu.Unlock()
	if e != nil || a == get() {
		t.Fatal("首页未刷新")
	}
}

func TestFailedMigrationKeepsSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.json")
	if e := os.WriteFile(path, []byte("{broken"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := openStorage(path, "sqlite"); e == nil {
		t.Fatal("拒绝损坏源文件")
	}
	if _, e := os.Stat(filepath.Join(filepath.Dir(path), "store.sqlite")); !os.IsNotExist(e) {
		t.Fatal("迁移失败残留数据库")
	}
}
