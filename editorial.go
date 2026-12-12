package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"
)

type imagePolicy struct{}
type DailyCrawl struct {
	Date            string
	Runs, OK, Added int
}

func (d DailyCrawl) Rate() string {
	if d.Runs == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(d.OK)/float64(d.Runs))
}
func (s CrawlSource) inWindow(now time.Time) bool {
	t := now.Format("15:04")
	if s.StartAt == "" || s.EndAt == "" || s.StartAt == s.EndAt {
		return true
	}
	if s.StartAt < s.EndAt {
		return t >= s.StartAt && t < s.EndAt
	}
	return t >= s.StartAt || t < s.EndAt
}
func (s CrawlSource) rewrite(text string) string {
	for _, rule := range strings.Split(s.ReplaceRules, "\n") {
		a, b, ok := strings.Cut(strings.TrimSpace(rule), "=>")
		if ok && strings.TrimSpace(a) != "" {
			text = strings.ReplaceAll(text, strings.TrimSpace(a), strings.TrimSpace(b))
		}
	}
	return strings.TrimSpace(text)
}
func (s CrawlSource) rewriteHTML(text string) string {
	if s.ReplaceRules == "" {
		return text
	}
	var out strings.Builder
	start := 0
	for _, idx := range reAnyTag.FindAllStringIndex(text, -1) {
		if idx[0] > start {
			out.WriteString(html.EscapeString(s.rewrite(html.UnescapeString(text[start:idx[0]]))))
		}
		out.WriteString(text[idx[0]:idx[1]])
		start = idx[1]
	}
	out.WriteString(html.EscapeString(s.rewrite(html.UnescapeString(text[start:]))))
	return out.String()
}
func (a *App) articleActions(r *http.Request) (string, error) {
	s := a.store
	act := r.FormValue("task")
	ids := map[int]bool{}
	for _, v := range r.Form["article"] {
		ids[num(v)] = true
	}
	if len(ids) == 0 {
		return "", errors.New("请勾选文章")
	}
	if act == "refresh" || act == "check" {
		if len(ids) > 30 {
			return "", errors.New("每次最多检查或刷新 30 篇")
		}
		if act == "refresh" && r.FormValue("overwrite") != "yes" {
			return "", errors.New("请勾选确认覆盖选中的文章正文")
		}
		ok := 0
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		for id := range ids {
			art, exists := s.ArticleByID(0, id)
			if !exists || !isSafeHTTPURL(art.ExternalURL) || ctx.Err() != nil {
				continue
			}
			status := "正常"
			summary, body := "", ""
			var err error
			if act == "check" {
				src, _ := s.CrawlSourceByID(art.SourceID)
				_, _, _, err = a.crawler.fetchRaw(withRoute(ctx, "article", src.ProxyRoute), art.ExternalURL, 8*time.Second)
			} else {
				summary, body, err = a.crawler.FetchArticleLocalMirror(ctx, art, a.media)
			}
			if err != nil || act == "refresh" && body == "" {
				status = "异常"
			} else {
				ok++
			}
			s.mu.Lock()
			for i := range s.data.Articles {
				p := &s.data.Articles[i]
				if p.ID == id && p.ExternalURL == art.ExternalURL {
					p.CheckStatus = time.Now().Format("01-02 15:04") + " " + status
					if act == "refresh" && status == "正常" && p.ContentHTML == art.ContentHTML {
						p.ContentHTML = body
						p.Summary = summary
					}
					break
				}
			}
			err = s.saveLocked()
			s.mu.Unlock()
			if err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("处理成功 %d，异常或跳过 %d", ok, len(ids)-ok), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Articles {
		p := &s.data.Articles[i]
		if !ids[p.ID] {
			continue
		}
		switch act {
		case "publish":
			p.Pending = false
		case "hold":
			p.Pending = true
		case "pin":
			p.Pinned = !p.Pinned
		case "hot":
			p.Hot = !p.Hot
		case "recommend":
			p.Recommended = !p.Recommended
		default:
			return "", errors.New("无效操作")
		}
	}
	return "文章状态已更新", s.saveLocked()
}
