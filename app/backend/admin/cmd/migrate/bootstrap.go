package main

import (
	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/service/admins"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/cmder"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/migrator"
	"github.com/thor0155/go-framework/security"
	"go.uber.org/zap"
)

// bootstrapConfig is the first super admin (key "bootstrap" in
// configs/migrate*.yaml, docs/04-admin-service.md).
type bootstrapConfig struct {
	Email    string `mapstructure:"email"`
	Password string `mapstructure:"password"`
	// TOTPFile holds a TOTP secret the admin starts enrolled with:
	// development stacks only, so tests can sign in.
	TOTPFile    string `mapstructure:"totpFile"`
	TOTPKeyFile string `mapstructure:"totpKeyFile"`
}

// bootstrapRunner runs after the migrations: it creates the first super
// admin when admin_users is empty and an email is configured, and fails
// when admin_users is empty and none is.
type bootstrapRunner struct {
	cfg    bootstrapConfig
	mysql  db.MysqlDB
	logger *zap.Logger
}

func newBootstrapRunner(helper config.ConfigHelper, mysql db.MysqlDB, logger *zap.Logger) (*bootstrapRunner, error) {
	var cfg bootstrapConfig
	if err := helper.UnmarshalKey("bootstrap", &cfg); err != nil {
		return nil, err
	}
	return &bootstrapRunner{cfg: cfg, mysql: mysql, logger: logger.Named("bootstrap")}, nil
}

func (r *bootstrapRunner) Run(ctx cmder.CmderContext) {
	if len(ctx.GetErrors()) > 0 {
		return // a migration failed: admin_users may not be there
	}
	// admins first: once there are some, the bootstrap settings are not
	// looked at, so stale or removed ones never fail a deployment
	n, err := admind.NewAdminDao().Count(r.mysql.Client())
	if err != nil {
		ctx.Error(err)
		return
	}
	if n > 0 {
		r.logger.Info("admins exist: no first super admin to create")
		return
	}
	if r.cfg.Email == "" {
		// a back office nobody can sign in to: fail the deployment now
		ctx.Error(errors.New("no admin yet and no ADMIN_BOOTSTRAP_EMAIL: set ADMIN_BOOTSTRAP_EMAIL and " +
			"ADMIN_BOOTSTRAP_PASSWORD and run migrate again, or create one with `admin create` " +
			"(docs/04-admin-service.md)"))
		return
	}
	in := admins.BootstrapInput{Email: r.cfg.Email, Password: r.cfg.Password}
	if r.cfg.TOTPFile != "" {
		secret, err := security.ReadSecretFile(r.cfg.TOTPFile)
		if err != nil {
			ctx.Error(err)
			return
		}
		box, err := security.NewSecretBoxFromFile(r.cfg.TOTPKeyFile)
		if err != nil {
			ctx.Error(err)
			return
		}
		in.TOTPSecret, in.Box = secret, box
	}
	created, err := admins.Bootstrap(r.mysql.Client(), in)
	if err != nil {
		ctx.Error(err)
		return
	}
	if created {
		r.logger.Info("first super admin created", zap.String("email", r.cfg.Email), zap.Bool("totp_enrolled", in.TOTPSecret != ""))
	} else {
		r.logger.Info("admins exist: no first super admin created") // another migrate got there first
	}
}

// provideRunners runs the migrations, then the bootstrap.
func provideRunners(gorm *migrator.GormMigrationCmder, b *bootstrapRunner) []migrator.MigrationRunner {
	return []migrator.MigrationRunner{gorm, b}
}
