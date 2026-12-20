package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

//go:embed github_sites.json
var githubSites []byte

type projectSite struct{ Name, URL, Category, Repo, Title string }

func (s *Store) importProjects() (string, error) {
	var rows []projectSite
	if err := json.Unmarshal(githubSites, &rows); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cats := map[string]int{}
	for _, c := range s.data.Categories {
		cats[c.Name] = c.ID
	}
	seen := map[string]bool{}
	id := 0
	for _, list := range [][]Site{s.data.Sites, s.data.Trash} {
		for _, st := range list {
			seen[domain(st.URL)] = true
			id = max(id, st.ID)
		}
	}
	before := len(s.data.Sites)
	missing := 0
	date := time.Now().Format("2006年01月02日")
	for _, p := range rows {
		h := domain(p.URL)
		if seen[h] || h == "" || !strings.HasPrefix(p.URL, "https://") || !isSafeHTTPURL(p.URL) {
			continue
		}
		cat := cats[p.Category]
		if cat == 0 {
			missing++
			continue
		}
		seen[h] = true
		id++
		s.data.Sites = append(s.data.Sites, Site{ID: id, Name: p.Name, URL: p.URL, Desc: p.Title + " · GitHub 项目 " + p.Repo, CategoryID: cat, Section: "normal", IconBg: "#20c4ab", ShowIconInCat: true, AddedAt: date})
	}
	n := len(s.data.Sites) - before
	if n > 0 {
		if err := s.saveLocked(); err != nil {
			s.data.Sites = s.data.Sites[:before]
			return "", err
		}
	}
	return fmt.Sprintf("新增 %d 站，重复或无效 %d，缺少对应分类 %d", n, len(rows)-n-missing, missing), nil
}
