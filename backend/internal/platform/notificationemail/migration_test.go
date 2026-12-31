package notificationemail

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNotificationEmailOutboxMigrationContract(t *testing.T) {
	jobsPath := filepath.Join("..", "..", "..", "..", "..", "linear-job", "backend", "db", "migrations", "jobs", "001_jobs_schema.sql")
	body, err := os.ReadFile(jobsPath)
	if os.IsNotExist(err) {
		t.Skip("sibling linear-job checkout not present")
	}
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(body))
	required := []string{
		"create table jobs.notification_email_outbox",
		"notification_email_outbox_dedupe_uidx",
		"notification_email_outbox_pending_idx",
		"employer_message_id",
		"next_attempt_at",
		"lease_token",
		"lease_expires_at",
		"provider_id",
		"dead_lettered_at",
		"suppressed_at",
	}
	for _, contract := range required {
		if !strings.Contains(sql, contract) {
			t.Errorf("migration is missing contract %q", contract)
		}
	}
}
