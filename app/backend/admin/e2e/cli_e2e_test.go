//go:build e2e

package e2e

import (
	"bytes"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

// The admin CLI and the bootstrap check run in the admin-migrate image of
// the compose stack (docker compose run), as an operator would run them:
// the exit code and the output are what is tested. COMPOSE_FILE_PATH
// overrides the compose file.

var composeFile = e2ekit.Env("COMPOSE_FILE_PATH", "../../../docker-compose.yaml")

// migrateRun runs the admin-migrate image with args and returns its output
// and exit code. env adds variables; stdin is fed to it.
func migrateRun(t *testing.T, env map[string]string, stdin string, args ...string) (string, int) {
	t.Helper()
	full := []string{"compose", "-f", composeFile, "--profile", "backend", "run", "--rm", "-T"}
	for k, v := range env {
		full = append(full, "-e", k+"="+v)
	}
	full = append(full, "admin-migrate")
	full = append(full, args...)
	cmd := exec.Command("docker", full...)
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out.String(), 0
	case errors.As(err, &exit):
		return out.String(), exit.ExitCode()
	default:
		t.Fatalf("docker compose run: %v", err)
		return "", 0
	}
}

func expectRun(t *testing.T, out string, code, wantCode int, want string) {
	t.Helper()
	require.Equal(t, wantCode, code, "exit code; output:\n%s", out)
	require.Contains(t, out, want)
}

// rootSQL runs statements as MySQL root in the compose stack.
func rootSQL(t *testing.T, sql string) {
	t.Helper()
	cmd := exec.Command("docker", "compose", "-f", composeFile, "exec", "-T", "mysql",
		"sh", "-c", `mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "$0"`, sql)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "mysql: %s", out)
}

// On a database of its own: migrate fails with no admin and no bootstrap
// email, admin create gets a first admin in, stale bootstrap settings are
// then ignored, and the last super admin cannot be demoted.
func TestCLIFirstAdmin(t *testing.T) {
	dbName := "admin_cli_e2e_" + strconv.FormatInt(time.Now().UnixNano()%1e9, 10)
	rootSQL(t, "CREATE DATABASE "+dbName)
	t.Cleanup(func() { rootSQL(t, "DROP DATABASE IF EXISTS "+dbName) })
	db := map[string]string{"DB_MYSQL_USER": "root", "DB_MYSQL_PASSWORD": e2ekit.Env("MYSQL_ROOT_PASSWORD", "root_dev_pw"),
		"DB_MYSQL_DBNAME": dbName}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range db {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	out, code := migrateRun(t, with(map[string]string{"ADMIN_BOOTSTRAP_EMAIL": ""}), "", "migrate")
	expectRun(t, out, code, 1, "no admin yet and no ADMIN_BOOTSTRAP_EMAIL")

	out, code = migrateRun(t, db, "Boss1234pass\n", "admin", "create", "--email", "Boss@Example.test", "--password-stdin")
	expectRun(t, out, code, 0, "created boss@example.test")
	out, code = migrateRun(t, db, "Boss1234pass\n", "admin", "create", "--email", "boss@example.test", "--password-stdin")
	expectRun(t, out, code, 1, "already exists")

	// admins exist: bootstrap settings that would not pass are not looked at
	out, code = migrateRun(t, with(map[string]string{"ADMIN_BOOTSTRAP_EMAIL": "new@example.test",
		"ADMIN_BOOTSTRAP_PASSWORD": "short", "ADMIN_BOOTSTRAP_TOTP_FILE": "/secrets/missing.totp"}), "", "migrate")
	expectRun(t, out, code, 0, "admins exist")

	out, code = migrateRun(t, db, "", "admin", "reset", "--email", "boss@example.test", "--role", "viewer")
	expectRun(t, out, code, 1, "the last active super admin cannot be demoted")
	// a disabled super admin enabled and demoted at once: boss stays the
	// active super admin, so it is allowed
	out, code = migrateRun(t, db, "Other1234pass\n", "admin", "create", "--email", "other@example.test", "--password-stdin")
	expectRun(t, out, code, 0, "created other@example.test")
	rootSQL(t, "UPDATE "+dbName+".admin_users SET status = 'disabled' WHERE email = 'other@example.test'")
	out, code = migrateRun(t, db, "", "admin", "reset", "--email", "other@example.test", "--activate", "--role", "viewer")
	expectRun(t, out, code, 0, ", viewer, active); their sessions are ended")

	out, code = migrateRun(t, db, "", "admin", "reset", "--email", "nobody@example.test", "--totp")
	expectRun(t, out, code, 1, "no admin with email")
	out, code = migrateRun(t, db, "", "admin", "reset", "--email", "boss@example.test")
	expectRun(t, out, code, 1, "nothing to reset")
	out, code = migrateRun(t, db, "", "admin", "create", "--email", "x@example.test")
	expectRun(t, out, code, 1, "no password")

	// cobra's own errors fail the process too (go-framework cmder)
	out, code = migrateRun(t, db, "", "admin", "reset", "--emial", "boss@example.test", "--totp")
	expectRun(t, out, code, 1, "unknown flag: --emial")
	out, code = migrateRun(t, db, "", "admin", "create", "extra")
	expectRun(t, out, code, 1, "unknown command")
}

// On the stack's admins: admin create, then admin reset ends the sessions
// (the dashboard's too), sets the password, clears TOTP and is audited as
// cli.
func TestCLIReset(t *testing.T) {
	sup := superAdmin(t)
	a := &Admin{Email: e2ekit.UniqueEmail("cli"), Password: "Cli1234pass"}
	out, code := migrateRun(t, nil, a.Password+"\n", "admin", "create", "--email", a.Email, "--name", "CLI viewer",
		"--role", "viewer", "--password-stdin", "--reason", "e2e")
	expectRun(t, out, code, 0, "created "+a.Email)
	signIn(t, a)                // enrolls TOTP
	c := dashboard(t, a.Access) // a viewer watches the dashboard
	typ, _ := read(t, c, 5*time.Second)
	require.EqualValues(t, dWelcome, typ, "want Welcome")

	// nothing to change: refused, and the session stays
	out, code = migrateRun(t, nil, "", "admin", "reset", "--email", a.Email, "--role", "viewer", "--activate")
	expectRun(t, out, code, 1, "nothing changed")
	r, next := raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	a.Refresh = next // rotated

	// a new password, TOTP cleared: the sessions end
	out, code = migrateRun(t, map[string]string{"ADMIN_PASSWORD": "Cli5678pass"}, "", "admin", "reset",
		"--email", a.Email, "--password", "--totp", "--reason", "e2e")
	expectRun(t, out, code, 0, "reset "+a.Email)
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh)
	require.Equal(t, 401, r.Status, "%s", r.Raw)
	expectDashboardEnded(t, c) // without Redis: the database's token version
	resp := call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": a.Password}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)
	a.Password = "Cli5678pass"
	s := login(t, a.Email, a.Password)
	require.True(t, s.EnrollRequired, "TOTP should be enrolled again: %+v", s)

	// audited as cli, newest first
	r = call(t, "GET", "/audit-logs?target_type=admin&target_id="+a.ID, nil, sup)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var logs []struct {
		Action     string `json:"action"`
		AdminEmail string `json:"admin_email"`
		Reason     string `json:"reason"`
	}
	r.Into(t, &logs)
	var cli []string
	for _, l := range logs {
		if l.AdminEmail == "cli" {
			require.Equal(t, "e2e", l.Reason, "reason")
			cli = append(cli, l.Action)
		}
	}
	require.Equal(t, []string{"admin.totp_reset", "admin.password_reset", "admin.create"}, cli, "cli audit actions")
}
