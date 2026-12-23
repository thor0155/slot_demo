package monitor

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"slotdemo/admin/internal/protocol"

	"github.com/cockroachdb/errors"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/thor0155/go-framework/mq"
	"github.com/thor0155/go-framework/realtime"
	"github.com/thor0155/go-framework/tracing"
	"github.com/vmihailenco/msgpack/v5"
	"go.uber.org/zap"
)

// The stream platform publishes to, the subject of a closed round, and the
// durable consumer every admin node shares: each event goes to one node.
const (
	stream       = "PLATFORM"
	roundClosed  = "platform.round.closed"
	consumerName = "admin-dashboard"
)

// retryWait is how long a failed step waits: reaching the stream at start,
// and an event Redis did not take (redelivered after it).
const retryWait = 2 * time.Second

// nicknameTimeout bounds the nickname lookup of an event.
const nicknameTimeout = time.Second

// roundClosedEvent is platform's events.RoundClosedEvent.
type roundClosedEvent struct {
	GameCode string    `json:"game_code"`
	RoundID  string    `json:"round_id"`
	UserID   string    `json:"user_id"`
	Bet      int64     `json:"bet"`
	Win      int64     `json:"win"`
	ClosedAt time.Time `json:"closed_at"`
}

// Consumer counts the closed rounds and pushes each round counted to the
// dashboards, and a big win also as BigWin. It is a lifecycle server.
type Consumer struct {
	nats    mq.NatsMQ
	tracing tracing.Messaging
	stats   *Stats
	svc     *Service
	rt      realtime.Messenger
	logger  *zap.Logger

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

func NewConsumer(nats mq.NatsMQ, tr tracing.Messaging, stats *Stats, svc *Service, rt realtime.Messenger,
	logger *zap.Logger) *Consumer {
	ctx, cancel := context.WithCancel(context.Background())
	return &Consumer{nats: nats, tracing: tr, stats: stats, svc: svc, rt: rt, logger: logger.Named("dashboard-consumer"),
		ctx: ctx, cancel: cancel, done: make(chan struct{})}
}

func (c *Consumer) Name() string { return "dashboard-consumer" }

// Start consumes until Close. The stream may not exist yet (nats-init makes
// it), so it is looked for until it does.
func (c *Consumer) Start() {
	defer close(c.done)
	var cc jetstream.ConsumeContext
	for {
		cons, err := c.consumer()
		if err == nil {
			if cc, err = cons.Consume(c.handle); err == nil {
				break
			}
		}
		c.logger.Warn("dashboard consumer not started; retrying", zap.Error(err))
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(retryWait):
		}
	}
	c.logger.Info("dashboard consumer started")
	<-c.ctx.Done()
	cc.Stop()
}

// consumer opens the shared durable consumer. A new one starts at the
// beginning of today, so a fresh admin still counts the whole day.
func (c *Consumer) consumer() (jetstream.Consumer, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
	defer cancel()
	js := c.nats.JetStream()
	if js == nil {
		return nil, errors.New("NATS is not connected")
	}
	now := time.Now().In(c.stats.loc)
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, c.stats.loc)
	cons, err := js.CreateConsumer(ctx, stream, jetstream.ConsumerConfig{
		Durable: consumerName, FilterSubject: roundClosed, AckPolicy: jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverByStartTimePolicy, OptStartTime: &from, AckWait: 30 * time.Second,
		MaxAckPending: 1000,
	})
	if errors.Is(err, jetstream.ErrConsumerExists) {
		return js.Consumer(ctx, stream, consumerName)
	}
	return cons, errors.WithStack(err)
}

// handle counts one event, in the trace of the spin that closed the round
// (platform's outbox carries it; StartConsume continues it).
func (c *Consumer) handle(msg jetstream.Msg) {
	sctx, span := c.tracing.StartConsume(c.ctx, mq.ConsumeMessage(msg))
	defer span.End()
	var ev roundClosedEvent
	if err := json.Unmarshal(msg.Data(), &ev); err != nil || ev.GameCode == "" || ev.RoundID == "" {
		c.logger.Error("bad round.closed event, dropped", append(tracing.LogFields(sctx),
			zap.ByteString("data", msg.Data()), zap.Error(err))...)
		_ = msg.Term()
		return
	}
	// the nickname is a nicety: a slow auth must not hold up the counting
	nctx, ncancel := context.WithTimeout(sctx, nicknameTimeout)
	nick := c.svc.Nickname(nctx, ev.UserID)
	ncancel()
	ctx, cancel := context.WithTimeout(sctx, 5*time.Second)
	defer cancel()
	r := &Round{GameCode: ev.GameCode, RoundID: ev.RoundID, UserID: ev.UserID, Nickname: nick,
		Bet: ev.Bet, Win: ev.Win, Big: c.stats.Big(ev.Bet, ev.Win), ClosedAt: ev.ClosedAt.UnixMilli()}
	if ev.Bet > 0 {
		r.Multiple = math.Round(float64(ev.Win)/float64(ev.Bet)*100) / 100
	}
	counted, err := c.stats.Record(ctx, r)
	if err != nil {
		c.logger.Warn("round not counted; redelivered later", append(tracing.LogFields(ctx),
			zap.String("round_id", ev.RoundID), zap.Error(err))...)
		_ = msg.NakWithDelay(retryWait)
		return
	}
	if err := msg.Ack(); err != nil {
		c.logger.Warn("ack round.closed", zap.Error(err)) // redelivered, and then not counted again
	}
	if !counted {
		return
	}
	b, err := msgpack.Marshal(r)
	if err != nil {
		return
	}
	// best effort: a dashboard that misses one catches up with the feed
	if err := c.rt.PublishGroup(ctx, protocol.DashboardGroup, protocol.TypeRoundFeed, b); err != nil {
		c.logger.Warn("push round", zap.Error(err))
	}
	if r.Big {
		if err := c.rt.PublishGroup(ctx, protocol.DashboardGroup, protocol.TypeBigWin, b); err != nil {
			c.logger.Warn("push big win", zap.Error(err))
		}
	}
}

// Close stops consuming; an event in hand is finished or redelivered.
func (c *Consumer) Close(ctx context.Context) error {
	c.cancel()
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
