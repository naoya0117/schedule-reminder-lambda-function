package notion

import (
	"testing"
	"time"

	"schedule-reminder/internal/domain/model"

	"github.com/jomei/notionapi"
)

func TestParseScheduleUsesReminderMessageFormula(t *testing.T) {
	page := schedulePageWithProperties(map[string]notionapi.Property{
		"リマインドメッセージ": &notionapi.FormulaProperty{
			Type: notionapi.PropertyTypeFormula,
			Formula: notionapi.Formula{
				Type:   notionapi.FormulaTypeString,
				String: "21:00に親MTGがあります",
			},
		},
	})

	schedule, err := (&Client{}).parseSchedule(page, testReminderConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if schedule.MessageTemplate != "21:00に親MTGがあります" {
		t.Fatalf("got %q", schedule.MessageTemplate)
	}
}

func testReminderConfig() *model.ReminderConfig {
	return &model.ReminderConfig{
		DatePropertyName:  "期限日",
		TitlePropertyName: "タイトル",
		Timezone:          time.FixedZone("JST", 9*3600),
	}
}

func schedulePageWithProperties(extra map[string]notionapi.Property) notionapi.Page {
	start := notionapi.Date(time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC))
	props := notionapi.Properties{
		"タイトル": &notionapi.TitleProperty{
			Type:  notionapi.PropertyTypeTitle,
			Title: []notionapi.RichText{richTextForTest("親MTG")},
		},
		"期限日": &notionapi.DateProperty{
			Type: notionapi.PropertyTypeDate,
			Date: &notionapi.DateObject{Start: &start},
		},
	}

	for key, value := range extra {
		props[key] = value
	}

	return notionapi.Page{
		ID:         notionapi.ObjectID("test-page"),
		URL:        "https://example.com/notion-page",
		Properties: props,
	}
}

func richTextForTest(value string) notionapi.RichText {
	return notionapi.RichText{
		Type:      notionapi.ObjectTypeText,
		Text:      &notionapi.Text{Content: value},
		PlainText: value,
	}
}
