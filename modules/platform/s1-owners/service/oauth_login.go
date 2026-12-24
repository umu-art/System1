package service

import (
	"context"
	"strings"

	"system1/platform/s1-owners/oauth"
	"system1/platform/s1-owners/store/sqlc"
)

// maxNameLen — длина колонок first_name и last_name.
const maxNameLen = 255

type OAuthLogin struct {
	q      sqlc.Querier
	client *oauth.Client
	login  *Login
}

func NewOAuthLogin(q sqlc.Querier, client *oauth.Client, login *Login) *OAuthLogin {
	return &OAuthLogin{q: q, client: client, login: login}
}

func (s *OAuthLogin) BuildRedirect(provider string) (oauth.Redirect, error) {
	return s.client.BuildRedirect(provider)
}

func (s *OAuthLogin) SignIn(ctx context.Context, cookie string, cb oauth.Callback) (string, error) {
	profile, err := s.client.FetchProfile(ctx, cookie, cb)
	if err != nil {
		return "", err
	}
	_, token, err := s.login.signInByEmail(ctx, profile.Email, func() (sqlc.GetOwnerWithRoleRow, error) {
		created, err := s.q.CreateOwnerWithNames(ctx, sqlc.CreateOwnerWithNamesParams{
			Email:     profile.Email,
			FirstName: nullable(trimName(profile.FirstName)),
			LastName:  nullable(trimName(profile.LastName)),
		})
		return sqlc.GetOwnerWithRoleRow(created), err
	})
	return token, err
}

func trimName(name string) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) > maxNameLen {
		r = r[:maxNameLen]
	}
	return strings.TrimSpace(string(r))
}
