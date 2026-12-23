package mails

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewMailer, wire.Bind(new(Sender), new(*SMTPMailer)))
