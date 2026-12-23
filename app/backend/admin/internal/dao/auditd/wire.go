package auditd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewAuditDao)
