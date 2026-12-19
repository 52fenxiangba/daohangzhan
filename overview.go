package main

import "time"

type overview struct {
	Today, Yesterday   Traffic
	Days               []Traffic
	Popular, Unmatched []Term
	Peak               int
}

func (s *Store) overview(now time.Time) overview {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o := overview{Peak: 0, Popular: cut(topTerms(s.data.Searches), 8), Unmatched: cut(topTerms(s.data.Unmatched), 8)}
	byDay := map[string]Traffic{}
	for _, row := range s.data.Traffic {
		byDay[row.Day] = row
	}
	for i := 29; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format(time.DateOnly)
		row := byDay[day]
		row.Day = day
		o.Peak = max(o.Peak, row.Visits)
		o.Days = append(o.Days, row)
	}
	o.Today, o.Yesterday = o.Days[29], o.Days[28]
	return o
}
