package server

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
)

func (s *Server) accountTrafficHistory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, 400, "invalid account id")
		return
	}
	history, err := s.accounts.TrafficHistory(id, time.Now())
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "account not found")
		return
	}
	if err != nil {
		writeError(w, 500, "database error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, history)
}
