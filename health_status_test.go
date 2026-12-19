package main

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestHealthReview(t *testing.T) {
	s := &Store{data: StoreData{Sites: []Site{{ID: 1, URL: "https://192.0.2.1/", LinkStatus: "dead", HTTPStatus: 403}}}}
	m := NewSiteMonitorService(s, false)
	if s.DashboardStats().DeadSiteCount != 0 || s.DashboardStats().ReviewCount != 1 {
		t.Fatal("legacy restricted")
	}
	for _, tc := range []struct {
		code int
		want string
	}{{403, "restricted"}, {429, "limited"}, {504, "timeout"}, {503, "review"}, {404, "dead"}, {410, "dead"}, {200, "ok"}} {
		m.client = &http.Client{Transport: directStub(tc.code)}
		st, _ := s.SiteByID(1)
		u := m.InspectSite(context.Background(), st, true, false)
		if u.LinkStatus != tc.want || u.DurationMS < 1 || tc.code != 200 && u.MarkMetaFetched {
			t.Fatal(u)
		}
		if _, err := s.ApplySiteMonitorResults([]SiteMonitorUpdate{u}); err != nil {
			t.Fatal(err)
		}
		if _, n := s.sitePage(0, "", "", 1, 10, tc.want); n != 1 {
			t.Fatal(tc)
		}
		if tc.code == 504 {
			if _, n := s.sitePage(0, "", "", 1, 10, "repeated"); n != 1 {
				t.Fatal("failure streak")
			}
		}
	}
	s.ApplySiteMonitorResults([]SiteMonitorUpdate{{SiteID: 1, CheckedURL: "https://old.invalid/", LinkStatus: "dead", HTTPStatus: 404}})
	st, _ := s.SiteByID(1)
	if st.LinkStatus != "ok" || st.CheckFailures != 0 {
		t.Fatal("recovery")
	}
	if healthClass("dead", 0, simplifyMonitorErr(errors.New("dial tcp: i/o timeout"))) != "timeout" {
		t.Fatal("timeout")
	}
}
