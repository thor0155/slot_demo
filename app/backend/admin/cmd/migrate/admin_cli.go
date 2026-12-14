package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"sync/atomic"

	"github.com/cockroachdb/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/thor0155/go-framework/cmder"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/migrator"

	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/rbac"
)

// failed is set when a command reports an error, so the process exits 1:
// the cmder server only logs them, and a deployment must see a failed
// migrate or admin command.
var failed atomic.Bool

// tracked marks the process failed when its command reports an error.
type tracked struct{ cmder.Cmder }

func (t tracked) Run(ctx cmder.CmderContext) {
	t.Cmder.Run(ctx)
	if len(ctx.GetErrors()) > 0 {
		failed.Store(true)
	}
}

// provideCmders: migrate (the migrations, then the bootstrap), migrate
// gorm, and the admin CLI (docs/04-admin-service.md).
func provideCmders(root *migrator.MigrateCmder, gorm *migrator.GormMigrationCmder, mysql db.MysqlDB) cmder.Cmders {
	return cmder.Cmders{
		tracked{root}, tracked{gorm},
		tracked{&adminCreateCmder{mysql: mysql}}, tracked{&adminResetCmder{mysql: mysql}},
	}
}

// password reads the password from stdin (one line) with --password-stdin,
// otherwise from ADMIN_PASSWORD: never from a flag, which would land in the
// shell history and the process list.
func password(fromStdin bool) (string, error) {
	if !fromStdin {
		return os.Getenv("ADMIN_PASSWORD"), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.Wrap(err, "read the password from stdin")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

const reasonDefault = "admin CLI"

// adminCreateCmder: admin create --email ... [--name ...] [--role ...].
type adminCreateCmder struct {
	mysql         db.MysqlDB
	email, name   string
	role, reason  string
	passwordStdin bool
}

func (*adminCreateCmder) Command() string { return "admin create" }
func (*adminCreateCmder) Description() string {
	return "create an admin (password from --password-stdin or ADMIN_PASSWORD); TOTP is enrolled on the first login"
}
func (*adminCreateCmder) ProvideArgs() cobra.PositionalArgs { return cobra.NoArgs }
func (c *adminCreateCmder) FlagSet(f *pflag.FlagSet) {
	f.StringVar(&c.email, "email", "", "the admin's email (required)")
	f.StringVar(&c.name, "name", "Super Admin", "the admin's name")
	f.StringVar(&c.role, "role", rbac.RoleSuperAdmin, "the admin's role")
	f.StringVar(&c.reason, "reason", reasonDefault, "the reason kept in the audit log")
	f.BoolVar(&c.passwordStdin, "password-stdin", false, "read the password from stdin")
}

func (c *adminCreateCmder) Run(ctx cmder.CmderContext) {
	pw, err := password(c.passwordStdin)
	if err != nil {
		ctx.Error(err)
		return
	}
	if pw == "" {
		ctx.Error(errors.New("no password: give --password-stdin or set ADMIN_PASSWORD"))
		return
	}
	a, err := admins.CLICreate(c.mysql.Client().WithContext(ctx), admins.CLICreateInput{
		Email: c.email, Name: c.name, Role: c.role, Password: pw, Reason: c.reason})
	if err != nil {
		ctx.Error(err)
		return
	}
	fmt.Println("created", admins.AdminLabel(a)+"; TOTP is enrolled on the first login")
}

// adminResetCmder: admin reset --email ... [--password-stdin] [--totp]
// [--activate] [--role ...].
type adminResetCmder struct {
	mysql                 db.MysqlDB
	email, role, reason   string
	passwordStdin, totp   bool
	activate, passwordEnv bool
}

func (*adminResetCmder) Command() string { return "admin reset" }
func (*adminResetCmder) Description() string {
	return "get an admin back in: a new password, TOTP cleared, enabled again or a new role; ends their sessions"
}
func (*adminResetCmder) ProvideArgs() cobra.PositionalArgs { return cobra.NoArgs }
func (c *adminResetCmder) FlagSet(f *pflag.FlagSet) {
	f.StringVar(&c.email, "email", "", "the admin's email (required)")
	f.BoolVar(&c.passwordStdin, "password-stdin", false, "set a new password, read from stdin")
	f.BoolVar(&c.passwordEnv, "password", false, "set a new password, read from ADMIN_PASSWORD")
	f.BoolVar(&c.totp, "totp", false, "clear TOTP: the admin enrolls again on the next login")
	f.BoolVar(&c.activate, "activate", false, "enable the admin and clear a login lockout")
	f.StringVar(&c.role, "role", "", "a new role")
	f.StringVar(&c.reason, "reason", reasonDefault, "the reason kept in the audit log")
}

func (c *adminResetCmder) Run(ctx cmder.CmderContext) {
	in := admins.CLIResetInput{Email: c.email, TOTP: c.totp, Activate: c.activate, Role: c.role, Reason: c.reason}
	if c.passwordStdin || c.passwordEnv {
		pw, err := password(c.passwordStdin)
		if err != nil {
			ctx.Error(err)
			return
		}
		if pw == "" {
			ctx.Error(errors.New("no password: give it on stdin or in ADMIN_PASSWORD"))
			return
		}
		in.Password = pw
	}
	a, err := admins.CLIReset(c.mysql.Client().WithContext(ctx), in)
	if err != nil {
		ctx.Error(err)
		return
	}
	fmt.Println("reset", admins.AdminLabel(a)+"; their sessions are ended")
}
