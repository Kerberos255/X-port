package server

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestPanelScheduleFailureReportsRollbackOutcome(t *testing.T) {
	schedule := errors.New("scheduler unavailable")
	rollback := errors.New("backup inaccessible")
	status, err := recoverPanelScheduleFailure(schedule, func() error { return rollback })
	if status != http.StatusInternalServerError || !errors.Is(err, schedule) ||
		!errors.Is(err, rollback) || !strings.Contains(err.Error(), "rollback could not be confirmed") {
		t.Fatalf("unexpected uncertain rollback: %d %v", status, err)
	}
	status, err = recoverPanelScheduleFailure(schedule, func() error { return nil })
	if status != http.StatusBadGateway || !errors.Is(err, schedule) || !strings.Contains(err.Error(), "previous binary restored") {
		t.Fatalf("unexpected confirmed rollback: %d %v", status, err)
	}
}
