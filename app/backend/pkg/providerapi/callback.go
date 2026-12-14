package providerapi

import "time"

// EventBalanceChanged is the event of a BalanceChanged callback.
const EventBalanceChanged = "balance.changed"

// BalanceChanged is the body of the callback platform POSTs to a provider's
// callback URL when a player linked to it gets a balance change outside the
// rounds of providers: a top-up, an admin adjustment.
//
// The provider answers 2xx once it took the change; anything else, or no
// answer in time, is retried with a growing delay for up to a day. Delivery
// is therefore at least once and not in order: deduplicate by LedgerID, and
// read the player's balance again (or compare LedgerIDs, which grow) rather
// than trust BalanceAfter of a late callback.
type BalanceChanged struct {
	Event        string    `json:"event"` // EventBalanceChanged
	LedgerID     string    `json:"ledger_id"`
	UserID       string    `json:"user_id"`
	Type         string    `json:"type"`   // deposit, admin_adjust, bonus
	Amount       int64     `json:"amount"` // signed, cents
	BalanceAfter int64     `json:"balance_after"`
	RefType      string    `json:"ref_type"` // payment, admin
	RefID        string    `json:"ref_id"`   // payment: the order ID
	CreatedAt    time.Time `json:"created_at"`
}
