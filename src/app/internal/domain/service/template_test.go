package service

import (
	"schedule-reminder/internal/domain/model"
	"strings"
	"testing"
	"time"
)

func TestBuildMessage_DueTimeUsesConfigTimezone(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	due := time.Date(2026, 5, 2, 21, 0, 0, 0, jst)

	schedule := &model.Schedule{
		Title:   "テスト予定",
		DueDate: due,
	}
	config := &model.ReminderConfig{
		MessageTemplate: "{title} {due_date} {due_time} {due_datetime}",
		Timezone:        jst,
	}

	got := BuildMessage(schedule, config, "当日")
	want := "テスト予定 2026-05-02 21:00 2026-05-02 21:00"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBuildMessage_DueTimeConvertsFromUTC(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	// Notion API may return UTC for date-only values; verify conversion.
	due := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC) // = 21:00 JST

	schedule := &model.Schedule{
		Title:   "テスト予定",
		DueDate: due,
	}
	config := &model.ReminderConfig{
		MessageTemplate: "{due_time}",
		Timezone:        jst,
	}

	got := BuildMessage(schedule, config, "当日")
	if !strings.Contains(got, "21:00") {
		t.Fatalf("expected 21:00 in JST, got %q", got)
	}
}
