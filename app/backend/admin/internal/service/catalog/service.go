// Package catalog is the game catalog and the announcements, which platform
// keeps and the platform site's lobby shows (docs/10-platform.md). As for
// members, each change is a call to platform, then an audit entry.
package catalog

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/upstream"
	"slotdemo/pkg/apierr"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/pkg/pbx"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/errorx"
)

var ProvideSet = wire.NewSet(NewService)

// Game is a catalog entry. IconURL is admin's own path to the icon.
type Game struct {
	Code      string    `json:"code"`
	Provider  string    `json:"provider"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Sort      int       `json:"sort"`
	LaunchURL string    `json:"launch_url"`
	IconURL   *string   `json:"icon_url"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// GameInput replaces a game's fields; a game never changes provider.
type GameInput struct {
	Provider  string `json:"provider"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Sort      int    `json:"sort"`
	LaunchURL string `json:"launch_url"`
}

// Provider is a game provider, as the catalog's provider choice shows it.
type Provider struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Announcement is a line the lobby shows between its start and end.
type Announcement struct {
	ID        string     `json:"id"`
	Text      string     `json:"text"`
	Sort      int        `json:"sort"`
	StartsAt  *time.Time `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	Operator  string     `json:"operator"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// AnnouncementInput is every field of an announcement. IdempotencyKey, on
// a create, makes platform answer a retry with the first announcement.
type AnnouncementInput struct {
	Text           string     `json:"text"`
	Sort           int        `json:"sort"`
	StartsAt       *time.Time `json:"starts_at"`
	EndsAt         *time.Time `json:"ends_at"`
	IdempotencyKey string     `json:"idempotency_key,omitempty"`
}

type Actor = admins.Actor

type Service struct {
	up    *upstream.Services
	audit *audit.Service
}

func NewService(up *upstream.Services, au *audit.Service) *Service {
	return &Service{up: up, audit: au}
}

// platformIcon is the start of platform's public icon path; IconPrefix
// replaces it in what admin hands on, as the admin web reaches admin only.
const platformIcon = "/api/platform/v1/games/"

// IconPath is admin's path to a game's icon (served by handler.catalog).
func IconPath(code string) string { return "/api/admin/v1/games/" + url.PathEscape(code) + "/icon" }

func (g *Game) adminIcon() {
	if g.IconURL == nil {
		return
	}
	v := ""
	if i := strings.Index(*g.IconURL, "?"); i >= 0 {
		v = (*g.IconURL)[i:]
	}
	p := IconPath(g.Code) + v
	g.IconURL = &p
}

func operator(by Actor) string { return "admin:" + strconv.FormatUint(by.Admin.ID, 10) }

// gameStatuses and providerStatuses are the statuses as platform keeps them.
var (
	gameStatuses = map[string]platformv1.GameStatus{
		"active":      platformv1.GameStatus_GAME_STATUS_ACTIVE,
		"maintenance": platformv1.GameStatus_GAME_STATUS_MAINTENANCE,
		"hidden":      platformv1.GameStatus_GAME_STATUS_HIDDEN,
	}
	providerStatuses = map[string]platformv1.ProviderStatus{
		"active":    platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE,
		"suspended": platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED,
	}
)

// nameOf is the name of an enum value in names.
func nameOf[E comparable](names map[string]E, v E) string {
	for n, x := range names {
		if x == v {
			return n
		}
	}
	return ""
}

// gameOf is platform's game with admin's icon path.
func gameOf(g *platformv1.Game) Game {
	out := Game{
		Code: g.GetCode(), Provider: g.GetProvider(), Name: g.GetName(), Status: nameOf(gameStatuses, g.GetStatus()),
		Sort: int(g.GetSort()), LaunchURL: g.GetLaunchUrl(),
		CreatedAt: g.GetCreatedAt().AsTime(), UpdatedAt: g.GetUpdatedAt().AsTime(),
	}
	if u := g.GetIconUrl(); u != "" {
		out.IconURL = &u
	}
	out.adminIcon()
	return out
}

func announcementOf(a *platformv1.Announcement) Announcement {
	return Announcement{
		ID: strconv.FormatUint(a.GetId(), 10), Text: a.GetText(), Sort: int(a.GetSort()),
		StartsAt: pbx.FromTimePtr(a.GetStartsAt()), EndsAt: pbx.FromTimePtr(a.GetEndsAt()), Operator: a.GetOperator(),
		CreatedAt: a.GetCreatedAt().AsTime(), UpdatedAt: a.GetUpdatedAt().AsTime(),
	}
}

// Games lists every game, hidden ones included.
func (s *Service) Games(ctx context.Context) ([]Game, error) {
	res, err := s.up.Games.ListGames(ctx, &platformv1.ListGamesRequest{})
	if err != nil {
		return nil, err
	}
	list := make([]Game, len(res.GetGames()))
	for i, g := range res.GetGames() {
		list[i] = gameOf(g)
	}
	return list, nil
}

func (s *Service) game(ctx context.Context, code string) (*Game, error) {
	list, err := s.Games(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Code == code {
			return &list[i], nil
		}
	}
	return nil, nil
}

// Providers lists the providers a game can belong to.
func (s *Service) Providers(ctx context.Context) ([]Provider, error) {
	res, err := s.up.Providers.ListProviders(ctx, &platformv1.ListProvidersRequest{})
	if err != nil {
		return nil, err
	}
	list := make([]Provider, len(res.GetProviders()))
	for i, p := range res.GetProviders() {
		list[i] = Provider{Code: p.GetCode(), Name: p.GetName(), Status: nameOf(providerStatuses, p.GetStatus())}
	}
	return list, nil
}

// gameFields are the fields an entry records.
func gameFields(g *Game) map[string]any {
	if g == nil {
		return nil
	}
	return map[string]any{"provider": g.Provider, "name": g.Name, "status": g.Status, "sort": g.Sort, "launch_url": g.LaunchURL}
}

// PutGame adds a game or replaces its fields. create says the admin means a
// new game: one with the code already is a conflict, not replaced unseen,
// unless it is this add's own earlier attempt (lostCreate).
// (platform refuses a game of another provider anyway.)
func (s *Service) PutGame(ctx context.Context, by Actor, code string, in GameInput, reason string, create bool) (*Game, error) {
	before, err := s.game(ctx, code)
	if err != nil {
		return nil, err
	}
	if create && before != nil {
		return s.lostCreate(ctx, by, before, in, reason)
	}
	status, ok := gameStatuses[in.Status]
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "status must be active, maintenance or hidden")
	}
	res, err := s.up.Games.PutGame(ctx, &platformv1.PutGameRequest{Code: code, Provider: in.Provider, Name: in.Name,
		Status: status, Sort: int32(in.Sort), LaunchUrl: in.LaunchURL}) //nolint:gosec // the handler bounds sort to int32
	if err != nil {
		return nil, err
	}
	after := gameOf(res.GetGame())
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionGamePut, TargetType: audit.TargetGame,
		TargetID: code, Before: gameFields(before), After: gameFields(&after), Reason: strings.TrimSpace(reason), IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &after, nil
}

// lostCreateWindow is how recently a game must have been made for an add
// to take it for its own earlier attempt: long enough for an operator to
// read the error and press Add again, short enough that a game seeded or
// onboarded before (one admin never recorded) is not claimed by an add.
const lostCreateWindow = 15 * time.Minute

// mayBeLostCreate says whether g may be an add's earlier attempt: it holds
// the very fields asked for and was made within lostCreateWindow.
func mayBeLostCreate(g *Game, in GameInput, now time.Time) bool {
	if g.Provider != in.Provider || g.Name != in.Name || g.Status != in.Status || g.Sort != in.Sort || g.LaunchURL != in.LaunchURL {
		return false
	}
	return now.Sub(g.CreatedAt) <= lostCreateWindow
}

// lostCreate answers an add of a game that exists. If it may be this add's
// earlier attempt (mayBeLostCreate) and has no entry since it last left the
// catalog (none, or a delete last), that attempt made it but failed to
// record it: the entry is written now, marked recorded_late, and the game
// returned. Otherwise the code is taken.
func (s *Service) lostCreate(ctx context.Context, by Actor, g *Game, in GameInput, reason string) (*Game, error) {
	taken := errorx.Errorf(apierr.CodeGameExists, "a game with this code exists")
	if !mayBeLostCreate(g, in, time.Now()) {
		return nil, taken
	}
	last, err := s.audit.Latest(ctx, audit.TargetGame, g.Code, audit.ActionGamePut, audit.ActionGameIcon, audit.ActionGameDelete)
	if err != nil {
		return nil, err
	}
	if last != nil && last.Action != audit.ActionGameDelete {
		return nil, taken
	}
	after := gameFields(g)
	after["recorded_late"] = true
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionGamePut, TargetType: audit.TargetGame,
		TargetID: g.Code, After: after, Reason: strings.TrimSpace(reason), IP: by.IP})
	if err != nil {
		return nil, err
	}
	return g, nil
}

// PutIcon replaces a game's icon; platform checks the image.
func (s *Service) PutIcon(ctx context.Context, by Actor, code string, data []byte) (*Game, error) {
	res, err := s.up.Games.SetGameIcon(ctx, &platformv1.SetGameIconRequest{Code: code, Image: data})
	if err != nil {
		return nil, err
	}
	after := gameOf(res.GetGame())
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionGameIcon, TargetType: audit.TargetGame,
		TargetID: code, After: map[string]any{"icon_url": after.IconURL, "bytes": len(data)}, IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &after, nil
}

// Icon reads a game's icon from platform, as the lobby does.
func (s *Service) Icon(ctx context.Context, code, query string, header http.Header) (*upstream.Raw, error) {
	p := platformIcon + url.PathEscape(code) + "/icon"
	if query != "" {
		p += "?" + query
	}
	return s.up.Platform.GetRaw(ctx, p, header)
}

// DeleteGame removes a game and its icon.
func (s *Service) DeleteGame(ctx context.Context, by Actor, code, reason string) error {
	before, err := s.game(ctx, code)
	if err != nil {
		return err
	}
	if before == nil {
		return s.lostDelete(ctx, by, audit.TargetGame, code, audit.ActionGameDelete, reason, "game not found",
			audit.ActionGamePut, audit.ActionGameIcon)
	}
	if _, err := s.up.Games.DeleteGame(ctx, &platformv1.DeleteGameRequest{Code: code}); err != nil {
		return err
	}
	return s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionGameDelete, TargetType: audit.TargetGame,
		TargetID: code, Before: gameFields(before), Reason: strings.TrimSpace(reason), IP: by.IP})
}

// lostDelete answers a delete of a target that is gone already. If its
// newest entry is not a delete, an earlier attempt (this one's first try,
// most likely) removed it but failed to record that: the entry is written
// now, marked recorded_late, with the last recorded state as before.
// Otherwise there is nothing to delete.
func (s *Service) lostDelete(ctx context.Context, by Actor, targetType, targetID, deleteAction, reason, notFound string, changes ...string) error {
	last, err := s.audit.Latest(ctx, targetType, targetID, append(changes, deleteAction)...)
	if err != nil {
		return err
	}
	if last == nil || last.Action == deleteAction {
		return errorx.Errorf(errorx.ErrorCodeNotFound, notFound)
	}
	var before any
	if last.Action != audit.ActionGameIcon { // the others record the fields
		before = last.After
	}
	return s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: deleteAction, TargetType: targetType,
		TargetID: targetID, Before: before, After: map[string]bool{"recorded_late": true}, Reason: strings.TrimSpace(reason), IP: by.IP})
}

// Announcements lists every announcement, past and future ones included.
func (s *Service) Announcements(ctx context.Context) ([]Announcement, error) {
	res, err := s.up.Announcements.ListAnnouncements(ctx, &platformv1.ListAnnouncementsRequest{})
	if err != nil {
		return nil, err
	}
	list := make([]Announcement, len(res.GetAnnouncements()))
	for i, a := range res.GetAnnouncements() {
		list[i] = announcementOf(a)
	}
	return list, nil
}

func (s *Service) announcement(ctx context.Context, id uint64) (*Announcement, error) {
	list, err := s.Announcements(ctx)
	if err != nil {
		return nil, err
	}
	want := strconv.FormatUint(id, 10)
	for i := range list {
		if list[i].ID == want {
			return &list[i], nil
		}
	}
	return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "announcement not found")
}

func noticeFields(a *Announcement) map[string]any {
	return map[string]any{"text": a.Text, "sort": a.Sort, "starts_at": a.StartsAt, "ends_at": a.EndsAt}
}

func (s *Service) CreateAnnouncement(ctx context.Context, by Actor, in AnnouncementInput) (*Announcement, error) {
	res, err := s.up.Announcements.CreateAnnouncement(ctx, &platformv1.CreateAnnouncementRequest{
		Text: in.Text, Sort: int32(in.Sort), StartsAt: pbx.TimePtr(in.StartsAt), EndsAt: pbx.TimePtr(in.EndsAt), //nolint:gosec // the handler bounds sort to int32
		Operator: operator(by), IdempotencyKey: in.IdempotencyKey})
	if err != nil {
		return nil, err
	}
	a := announcementOf(res.GetAnnouncement())
	// a retry gets the first announcement back: recorded once
	if done, err := s.audit.Exists(ctx, audit.ActionNoticeCreate, audit.TargetNotice, a.ID); err != nil || done {
		if err != nil {
			return nil, err
		}
		return &a, nil
	}
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionNoticeCreate,
		TargetType: audit.TargetNotice, TargetID: a.ID, After: noticeFields(&a), IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Service) UpdateAnnouncement(ctx context.Context, by Actor, id uint64, in AnnouncementInput) (*Announcement, error) {
	before, err := s.announcement(ctx, id)
	if err != nil {
		return nil, err
	}
	res, err := s.up.Announcements.UpdateAnnouncement(ctx, &platformv1.UpdateAnnouncementRequest{
		Id: id, Text: in.Text, Sort: int32(in.Sort), StartsAt: pbx.TimePtr(in.StartsAt), EndsAt: pbx.TimePtr(in.EndsAt), //nolint:gosec // the handler bounds sort to int32
		Operator: operator(by)})
	if err != nil {
		return nil, err
	}
	a := announcementOf(res.GetAnnouncement())
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionNoticeUpdate,
		TargetType: audit.TargetNotice, TargetID: a.ID, Before: noticeFields(before), After: noticeFields(&a), IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Service) DeleteAnnouncement(ctx context.Context, by Actor, id uint64) error {
	before, err := s.announcement(ctx, id)
	if err != nil && errorx.GetCode(err) == errorx.ErrorCodeNotFound {
		return s.lostDelete(ctx, by, audit.TargetNotice, strconv.FormatUint(id, 10), audit.ActionNoticeDelete, "",
			"announcement not found", audit.ActionNoticeCreate, audit.ActionNoticeUpdate)
	}
	if err != nil {
		return err
	}
	if _, err := s.up.Announcements.DeleteAnnouncement(ctx, &platformv1.DeleteAnnouncementRequest{Id: id}); err != nil {
		return err
	}
	return s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionNoticeDelete,
		TargetType: audit.TargetNotice, TargetID: before.ID, Before: noticeFields(before), IP: by.IP})
}
