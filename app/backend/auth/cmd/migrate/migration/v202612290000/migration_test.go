package v202612290000_test

import (
	"os"
	"testing"
	"time"

	"slotdemo/auth/cmd/migrate/migration"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/testenv"
	"gorm.io/gorm"
)

// the schema before this migration
var mysqlEnv = testenv.MySQL{Init: func(g *gorm.DB) error {
	return gormigrate.New(g, gormigrate.DefaultOptions, migration.GetGormMigrations()).MigrateTo("202612230000")
}}

func TestMain(m *testing.M) {
	code := m.Run()
	mysqlEnv.Stop()
	os.Exit(code)
}

// Existing families end 30 days after their first token, every token of the
// family alike.
func TestBackfillsTheSessionEnd(t *testing.T) {
	g := mysqlEnv.DB(t)
	start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	insert := func(family string, hash byte, created time.Time) {
		require.NoError(t, g.Exec(`INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at, created_at)
			VALUES (1, ?, ?, ?, ?)`, family, append(make([]byte, 31), hash), created.Add(7*24*time.Hour), created).Error)
	}
	insert("a", 1, start)
	insert("a", 2, start.Add(3*24*time.Hour))
	insert("b", 3, start.Add(time.Hour))
	// rotated on day 28: it would outlive the session by 5 days
	insert("a", 4, start.Add(28*24*time.Hour))

	require.NoError(t, gormigrate.New(g, gormigrate.DefaultOptions, migration.GetGormMigrations()).MigrateTo("202612290000"))

	var rows []struct {
		FamilyID         string
		ExpiresAt        time.Time
		SessionExpiresAt time.Time
	}
	require.NoError(t, g.Raw("SELECT family_id, expires_at, session_expires_at FROM refresh_tokens ORDER BY id").Scan(&rows).Error)
	require.Len(t, rows, 4)
	end := start.Add(30 * 24 * time.Hour)
	assert.True(t, rows[0].SessionExpiresAt.Equal(end), rows[0].SessionExpiresAt)
	assert.True(t, rows[1].SessionExpiresAt.Equal(end), rows[1].SessionExpiresAt)
	assert.True(t, rows[2].SessionExpiresAt.Equal(end.Add(time.Hour)), rows[2].SessionExpiresAt)
	assert.True(t, rows[3].SessionExpiresAt.Equal(end), rows[3].SessionExpiresAt)
	// expiry cut to the session's end; the others already ended before it
	assert.True(t, rows[3].ExpiresAt.Equal(end), rows[3].ExpiresAt)
	assert.True(t, rows[0].ExpiresAt.Equal(start.Add(7*24*time.Hour)), rows[0].ExpiresAt)
}
