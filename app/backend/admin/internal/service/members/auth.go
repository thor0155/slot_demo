package members

import (
	"context"
	"strconv"

	"slotdemo/admin/internal/service/upstream"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"
	"slotdemo/pkg/pbx"

	"github.com/thor0155/go-framework/errorx"
)

// The members live in auth, read and changed through its gRPC UserService.

var statusNames = map[authv1.UserStatus]string{
	authv1.UserStatus_USER_STATUS_PENDING: StatusPending,
	authv1.UserStatus_USER_STATUS_ACTIVE:  StatusActive,
	authv1.UserStatus_USER_STATUS_BANNED:  StatusBanned,
}

// statusOf is the status for auth; "" is any.
func statusOf(name string) (authv1.UserStatus, error) {
	if name == "" {
		return authv1.UserStatus_USER_STATUS_UNSPECIFIED, nil
	}
	for s, n := range statusNames {
		if n == name {
			return s, nil
		}
	}
	return 0, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "status must be pending, active or banned")
}

// MemberOf is a member as auth answers it.
func MemberOf(u *authv1.User) Member {
	return Member{
		ID: strconv.FormatUint(u.GetId(), 10), Email: u.GetEmail(), Nickname: u.GetNickname(),
		Status: statusNames[u.GetStatus()], TotpEnabled: u.GetTotpEnabled(),
		LastLoginAt: pbx.FromTimePtr(u.GetLastLoginAt()), CreatedAt: u.GetCreatedAt().AsTime(),
	}
}

func detailOf(d *authv1.UserDetail) *Detail {
	out := &Detail{
		Member: MemberOf(d.GetUser()), LastLoginIP: d.GetLastLoginIp(), FailedLoginCount: d.GetFailedLoginCount(),
		LockedUntil: pbx.FromTimePtr(d.GetLockedUntil()), RecentLogins: make([]Login, len(d.GetRecentLogins())),
	}
	for i, l := range d.GetRecentLogins() {
		out.RecentLogins[i] = Login{IP: l.GetIp(), UserAgent: l.GetUserAgent(), Result: l.GetResult(), CreatedAt: l.GetCreatedAt().AsTime()}
	}
	return out
}

// ByIDs reads the members with these IDs (at most 100), in auth's order; a
// member whose record is gone is left out.
func ByIDs(ctx context.Context, up *upstream.Services, ids []uint64) ([]Member, error) {
	if len(ids) == 0 {
		return []Member{}, nil
	}
	res, err := up.Users.ListUsers(ctx, &authv1.ListUsersRequest{Ids: ids, Page: pbx.Request(1, len(ids))})
	if err != nil {
		return nil, err
	}
	out := make([]Member, len(res.GetUsers()))
	for i, u := range res.GetUsers() {
		out[i] = MemberOf(u)
	}
	return out, nil
}
