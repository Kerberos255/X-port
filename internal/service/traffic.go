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
	Months []TrafficMonth `json:"months"`
	Since  string         `json:"since"`
}

func (s *Accounts) TrafficHistory(id int64, now time.Time) (TrafficHistory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	head := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	records, err := s.store.AccountMonthlyTraffic(id, head.AddDate(0, -11, 0).Format("2006-01"), head.Format("2006-01"))
	if err != nil {
		return TrafficHistory{}, err
	}
	sinceText, err := s.store.TrafficCoverage()
	if err != nil {
		return TrafficHistory{}, err
	}
	since, err := time.Parse(time.RFC3339, sinceText)
	if err != nil {
		return TrafficHistory{}, err
	}
	createdAt, err := s.store.AccountCreatedAt(id)
	if err != nil {
		return TrafficHistory{}, err
	}
	if created := time.UnixMilli(createdAt); createdAt > 0 && !created.After(now) && created.After(since) {
		since = created
	}
	since = since.In(now.Location())
	sinceMonth := since.Format("2006-01")
	index := map[string]store.MonthlyTraffic{}
	for _, t := range records {
		index[t.Month] = t
	}
	result := TrafficHistory{Since: since.Format("2006-01-02"), Months: make([]TrafficMonth, 0, 12)}
	for n := 0; n < 12; n++ {
		month := head.AddDate(0, -n, 0).Format("2006-01")
		status := "recorded"
		switch {
		case month < sinceMonth:
			status = "unrecorded"
		case month == sinceMonth:
			status = "partial"
		}
		t := index[month]
		result.Months = append(result.Months, TrafficMonth{Month: month, Up: t.Up, Down: t.Down, Status: status})
	}
	return result, nil
}
