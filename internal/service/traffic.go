package service

import (
	"time"

	"github.com/Kerberos255/X-port/internal/store"
)

type TrafficMonth struct {
	Month  string `json:"month"`
	Up     int64  `json:"up"`
	Down   int64  `json:"down"`
	Status string `json:"status"`
}

type TrafficHistory struct {
	Months        []TrafficMonth `json:"months"`
	Since         string         `json:"since"`
	MonthTotal    int64          `json:"monthTotal"`
	LifetimeTotal int64          `json:"lifetimeTotal"`
}

func (s *Accounts) TrafficHistory(id int64, now time.Time) (TrafficHistory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	head := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	snapshot, err := s.store.ReadAccountTraffic(id, store.FirstTrafficMonth(now).Format("2006-01"), head.Format("2006-01"))
	if err != nil {
		return TrafficHistory{}, err
	}
	since, err := time.Parse(time.RFC3339, snapshot.Since)
	if err != nil {
		return TrafficHistory{}, err
	}
	if created := time.UnixMilli(snapshot.CreatedAt); snapshot.CreatedAt > 0 && !created.After(now) && created.After(since) {
		since = created
	}
	since = since.In(now.Location())
	sinceMonth := since.Format("2006-01")
	index := map[string]store.MonthlyTraffic{}
	for _, t := range snapshot.Months {
		index[t.Month] = t
	}
	current := index[head.Format("2006-01")]
	result := TrafficHistory{MonthTotal: (current.Up - current.DisplayBaseUp) + (current.Down - current.DisplayBaseDown), LifetimeTotal: snapshot.Lifetime, Since: since.Format("2006-01-02"), Months: make([]TrafficMonth, 0, store.TrafficHistoryMonths)}
	for n := 0; n < store.TrafficHistoryMonths; n++ {
		month := head.AddDate(0, -n, 0).Format("2006-01")
		t, exists := index[month]
		status := "recorded"
		switch {
		case month < sinceMonth && !exists:
			status = "unrecorded"
		case month <= sinceMonth:
			status = "partial"
		}
		result.Months = append(result.Months, TrafficMonth{Month: month, Up: t.Up, Down: t.Down, Status: status})
	}
	return result, nil
}
