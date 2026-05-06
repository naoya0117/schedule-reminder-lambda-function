package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"schedule-reminder/internal/domain/calculator"
	"schedule-reminder/internal/domain/model"
	"schedule-reminder/internal/infrastructure/notifier"
	"strings"
	"time"
)

const (
	sendMaxAttempts = 3
	sendBaseDelay   = 500 * time.Millisecond
)

// NotionClient interface for Notion operations
type NotionClient interface {
	LoadReminderConfigs(ctx context.Context, masterDBID string) ([]*model.ReminderConfig, error)
	FetchSchedules(ctx context.Context, config *model.ReminderConfig, today time.Time) ([]*model.Schedule, error)
}

// ReminderService orchestrates the reminder processing logic
type ReminderService struct {
	notionClient NotionClient
	masterDBID   string
}

// NewReminderService creates a new reminder service
func NewReminderService(notionClient NotionClient, masterDBID string) *ReminderService {
	return &ReminderService{
		notionClient: notionClient,
		masterDBID:   masterDBID,
	}
}

// ProcessReminders is the main entry point for processing reminders
func (s *ReminderService) ProcessReminders(ctx context.Context) error {
	// Load all reminder configurations
	configs, err := s.notionClient.LoadReminderConfigs(ctx, s.masterDBID)
	if err != nil {
		return fmt.Errorf("failed to load configurations: %w", err)
	}

	fmt.Printf("Loaded %d reminder configurations\n", len(configs))

	// Process each configuration
	totalNotifications := 0
	for _, config := range configs {
		count, err := s.processConfig(ctx, config)
		if err != nil {
			fmt.Printf("Error processing config %s: %v\n", config.Name, err)
			continue // Continue with other configs even if one fails
		}
		totalNotifications += count
	}

	fmt.Printf("Sent %d notifications total\n", totalNotifications)
	return nil
}

// processConfig processes a single reminder configuration
func (s *ReminderService) processConfig(ctx context.Context, config *model.ReminderConfig) (int, error) {
	fmt.Printf("Processing: %s\n", config.Name)

	// Get today's date in the configured timezone
	today := time.Now().In(config.Timezone)

	// Fetch schedules from the target database
	schedules, err := s.notionClient.FetchSchedules(ctx, config, today)
	if err != nil {
		return 0, fmt.Errorf("failed to fetch schedules: %w", err)
	}

	fmt.Printf("  Found %d schedules\n", len(schedules))

	// Create business day calculator
	holidays := loadHolidays(config.Timezone)
	calc := calculator.NewBusinessDayCalculator(holidays, config.Timezone)

	// Process each schedule
	notificationCount := 0
	for _, schedule := range schedules {
		// Evaluate which timings should trigger today
		timings := s.evaluateTimings(schedule, config, today, calc)

		if len(timings) > 0 {
			fmt.Printf("    - %s (Due: %s) -> Timings: %v\n",
				schedule.Title,
				schedule.DueDate.Format("2006-01-02"),
				timings)

			// Send notifications for each triggered timing
			for _, timing := range timings {
				if err := s.sendNotification(ctx, schedule, config, timing); err != nil {
					fmt.Printf("      Error sending notification: %v\n", err)
					continue
				}
				notificationCount++
			}
		}
	}

	return notificationCount, nil
}

// evaluateTimings determines which reminder timings should trigger today
func (s *ReminderService) evaluateTimings(schedule *model.Schedule, config *model.ReminderConfig, today time.Time, calc *calculator.BusinessDayCalculator) []string {
	var triggered []string

	timings := config.ReminderTimings
	if len(schedule.ReminderTimings) > 0 {
		timings = schedule.ReminderTimings
	}

	for _, timing := range timings {
		reminderDate, err := calculator.ParseAndCalculateReminderDate(schedule.DueDate, timing, calc)
		if err != nil {
			fmt.Printf("      Warning: failed to calculate reminder date for '%s': %v\n", timing, err)
			continue
		}

		if calculator.IsSameDate(reminderDate, today, config.Timezone) {
			triggered = append(triggered, timing)
		}
	}

	return triggered
}

// sendNotification sends a single notification
func (s *ReminderService) sendNotification(ctx context.Context, schedule *model.Schedule, config *model.ReminderConfig, timing string) error {
	// Build message from template
	message := BuildMessage(schedule, config, timing)

	destination := config.WebhookURL
	if strings.ToLower(config.NotificationChannel) == "line" {
		destination = config.LineRecipientID
	}

	// Create notification
	notification := &model.Notification{
		Schedule:    schedule,
		Config:      config,
		Timing:      timing,
		Message:     message,
		Destination: destination,
	}

	// Create notifier
	n, err := notifier.CreateNotifier(config)
	if err != nil {
		return fmt.Errorf("failed to create notifier: %w", err)
	}

	// Send notification
	if err := sendWithRetry(ctx, n, notification); err != nil {
		return fmt.Errorf("failed to send notification: %w", err)
	}

	fmt.Printf("      ✓ Sent %s notification\n", n.Type())
	return nil
}

func sendWithRetry(ctx context.Context, n notifier.Notifier, notification *model.Notification) error {
	var lastErr error
	for attempt := 1; attempt <= sendMaxAttempts; attempt++ {
		if err := n.Send(ctx, notification); err != nil {
			lastErr = err
			if attempt == sendMaxAttempts {
				break
			}
			delay := time.Duration(attempt) * sendBaseDelay
			fmt.Printf("      Warning: send failed (%s), retrying in %s (attempt %d/%d)\n",
				err, delay, attempt+1, sendMaxAttempts)
			if !sleepWithContext(ctx, delay) {
				return fmt.Errorf("retry canceled: %w", ctx.Err())
			}
			continue
		}
		return nil
	}
	return lastErr
}

func sleepWithContext(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// loadHolidays loads holiday data from an external API.
func loadHolidays(timezone *time.Location) []time.Time {
	holidayAPIURL := strings.TrimSpace(os.Getenv("HOLIDAY_API_URL"))
	if holidayAPIURL == "" {
		return []time.Time{}
	}

	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest("GET", holidayAPIURL, nil)
	if err != nil {
		fmt.Printf("Warning: failed to create holiday API request: %v\n", err)
		return []time.Time{}
	}

	resp, err := client.Do(req)
	if err != nil {
		fmt.Printf("Warning: failed to fetch holidays: %v\n", err)
		return []time.Time{}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fmt.Printf("Warning: holiday API returned status %d\n", resp.StatusCode)
		return []time.Time{}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Printf("Warning: failed to read holiday API response: %v\n", err)
		return []time.Time{}
	}

	var payload map[string]string
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Printf("Warning: failed to parse holiday API response: %v\n", err)
		return []time.Time{}
	}

	holidays := make([]time.Time, 0, len(payload))
	for dateStr := range payload {
		date, err := time.ParseInLocation("2006-01-02", dateStr, timezone)
		if err != nil {
			fmt.Printf("Warning: failed to parse holiday date %s: %v\n", dateStr, err)
			continue
		}
		holidays = append(holidays, date)
	}

	return holidays
}
