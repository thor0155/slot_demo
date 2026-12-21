package handler

import (
	"context"

	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/members"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"
	"slotdemo/pkg/pbx"

	"google.golang.org/grpc"
)

// usersServer serves slotdemo.auth.v1.UserService for the admin service on
// the gRPC port, which the gateway never routes; the internal token is
// checked by the server's interceptor (ProvideGrpcInterceptors). The
// request fields' rules are in the .proto file, checked before these run.
type usersServer struct {
	authv1.UnimplementedUserServiceServer
	members *members.Service
}

func NewUsersServer(m *members.Service) *usersServer {
	return &usersServer{members: m}
}

func (s *usersServer) Register(r grpc.ServiceRegistrar) { authv1.RegisterUserServiceServer(r, s) }

func (s *usersServer) ListUsers(ctx context.Context, req *authv1.ListUsersRequest) (*authv1.ListUsersResponse, error) {
	page := pbx.PageOf(req.GetPage())
	users, total, err := s.members.List(ctx, userd.ListFilter{
		Keyword: req.GetKeyword(), Status: statusName(req.GetStatus()), IDs: req.GetIds(),
		Offset: page.Offset(), Limit: page.Size,
	})
	if err != nil {
		return nil, err
	}
	out := &authv1.ListUsersResponse{Users: make([]*authv1.User, len(users)), Page: page.Info(total)}
	for i, u := range users {
		out.Users[i] = userMessage(u)
	}
	return out, nil
}

func (s *usersServer) GetUser(ctx context.Context, req *authv1.GetUserRequest) (*authv1.GetUserResponse, error) {
	d, err := s.members.Get(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	detail := &authv1.UserDetail{
		User:             userMessage(d.UserView),
		LastLoginIp:      d.LastLoginIP,
		FailedLoginCount: d.FailedLoginCount,
		LockedUntil:      pbx.TimePtr(d.LockedUntil),
		RecentLogins:     make([]*authv1.Login, len(d.RecentLogins)),
	}
	for i, l := range d.RecentLogins {
		detail.RecentLogins[i] = &authv1.Login{Ip: l.IP, UserAgent: l.UserAgent, Result: l.Result, CreatedAt: pbx.Time(l.CreatedAt)}
	}
	return &authv1.GetUserResponse{User: detail}, nil
}

func (s *usersServer) SetUserStatus(ctx context.Context, req *authv1.SetUserStatusRequest) (*authv1.SetUserStatusResponse, error) {
	u, err := s.members.SetStatus(ctx, req.GetId(), statusName(req.GetStatus()))
	if err != nil {
		return nil, err
	}
	return &authv1.SetUserStatusResponse{User: userMessage(u)}, nil
}

func (s *usersServer) ResetUserTotp(ctx context.Context, req *authv1.ResetUserTotpRequest) (*authv1.ResetUserTotpResponse, error) {
	u, replayed, err := s.members.ResetTOTP(ctx, req.GetId(), req.GetIdempotencyKey())
	if err != nil {
		return nil, err
	}
	return &authv1.ResetUserTotpResponse{User: userMessage(u), Replayed: replayed}, nil
}

var statusNames = map[authv1.UserStatus]string{
	authv1.UserStatus_USER_STATUS_PENDING: entity.UserStatusPending,
	authv1.UserStatus_USER_STATUS_ACTIVE:  entity.UserStatusActive,
	authv1.UserStatus_USER_STATUS_BANNED:  entity.UserStatusBanned,
}

// statusName is the stored status; UNSPECIFIED is "" (any).
func statusName(s authv1.UserStatus) string { return statusNames[s] }

func statusOf(name string) authv1.UserStatus {
	for s, n := range statusNames {
		if n == name {
			return s
		}
	}
	return authv1.UserStatus_USER_STATUS_UNSPECIFIED
}

func userMessage(u *model.UserView) *authv1.User {
	return &authv1.User{
		Id: u.ID, Email: u.Email, Nickname: u.Nickname, Status: statusOf(u.Status), TotpEnabled: u.TotpEnabled,
		LastLoginAt: pbx.TimePtr(u.LastLoginAt), CreatedAt: pbx.Time(u.CreatedAt),
	}
}
