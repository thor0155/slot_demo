package v202612120000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// A settled round keeps its ledger entry IDs as transactions with the IDs
// "settle:{round_id}:bet" and "settle:{round_id}:win" (":" never occurs in
// IDs callers send), which is how settle answers a retry.
var GormMigration = &gormigrate.Migration{
	ID: "202612120000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&Round{}, &RoundTransaction{}); err != nil {
			return err
		}
		if !tx.Migrator().HasTable(&SettledRound{}) {
			return nil
		}
		for _, q := range []string{
			`INSERT INTO rounds (game_code, round_id, user_id, status, mode, bet, win, balance_after, created_at, updated_at)
			 SELECT game_code, round_id, user_id, 'closed', 'settle', bet, win, balance_after, created_at, created_at FROM settled_rounds`,
			`INSERT INTO round_transactions (game_code, tx_id, round_id, user_id, type, amount, final, ledger_id, balance_after, created_at)
			 SELECT game_code, CONCAT('settle:', round_id, ':bet'), round_id, user_id, 'debit', bet, FALSE, bet_entry_id, balance_after, created_at
			 FROM settled_rounds WHERE bet_entry_id <> 0`,
			`INSERT INTO round_transactions (game_code, tx_id, round_id, user_id, type, amount, final, ledger_id, balance_after, created_at)
			 SELECT game_code, CONCAT('settle:', round_id, ':win'), round_id, user_id, 'credit', win, TRUE, win_entry_id, balance_after, created_at
			 FROM settled_rounds WHERE win_entry_id <> 0`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
		}
		return tx.Migrator().DropTable(&SettledRound{})
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&SettledRound{}); err != nil {
			return err
		}
		// Only settled rounds fit the old table; rounds of the newer calls are dropped.
		if err := tx.Exec(`INSERT INTO settled_rounds (game_code, round_id, user_id, bet, win, balance_after, bet_entry_id, win_entry_id, created_at)
			SELECT r.game_code, r.round_id, r.user_id, r.bet, r.win, r.balance_after,
			       COALESCE(b.ledger_id, 0), COALESCE(w.ledger_id, 0), r.created_at
			FROM rounds r
			LEFT JOIN round_transactions b ON b.game_code = r.game_code AND b.tx_id = CONCAT('settle:', r.round_id, ':bet')
			LEFT JOIN round_transactions w ON w.game_code = r.game_code AND w.tx_id = CONCAT('settle:', r.round_id, ':win')
			WHERE r.mode = 'settle'`).Error; err != nil {
			return err
		}
		return tx.Migrator().DropTable(&RoundTransaction{}, &Round{})
	},
}
