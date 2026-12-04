package service_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"system1/platform/s1-owners/service"
)

const validProvider = `{
	"clientId": "client",
	"authUrl": "https://id.example.com/authorize",
	"tokenUrl": "https://id.example.com/token",
	"userInfoUrl": "https://id.example.com/info?format=json",
	"userInfoMethod": "form",
	"scope": "email",
	"emailPath": "user.email",
	"firstNamePath": "user.first_name",
	"lastNamePath": "user.last_name",
	"tokenWithDeviceId": true,
	"tokenWithRedirectUri": true
}`

func TestOAuthProvidersParse(t *testing.T) {
	var p service.OAuthProviders
	require.NoError(t, p.UnmarshalText([]byte(`{"example":`+validProvider+`}`)))
	require.Equal(t, service.OAuthProviders{"example": {
		ClientID:             "client",
		AuthURL:              "https://id.example.com/authorize",
		TokenURL:             "https://id.example.com/token",
		UserInfoURL:          "https://id.example.com/info?format=json",
		UserInfoMethod:       service.UserInfoForm,
		Scope:                "email",
		EmailPath:            "user.email",
		FirstNamePath:        "user.first_name",
		LastNamePath:         "user.last_name",
		TokenWithDeviceID:    true,
		TokenWithRedirectURI: true,
	}}, p)
}

func TestOAuthProvidersParseMinimal(t *testing.T) {
	var p service.OAuthProviders
	require.NoError(t, p.UnmarshalText([]byte(`{"example": {
		"clientId": "client",
		"authUrl": "https://id.example.com/authorize",
		"tokenUrl": "https://id.example.com/token",
		"userInfoUrl": "https://id.example.com/info",
		"userInfoMethod": "header",
		"emailPath": "email"
	}}`)))
	require.Equal(t, service.UserInfoHeader, p["example"].UserInfoMethod)
	require.Empty(t, p["example"].Scope)
}

func TestOAuthProvidersInvalid(t *testing.T) {
	tests := []struct {
		name string
		json string
	}{
		{"not json", `yandex`},
		{"empty", `{}`},
		{"array", `[]`},
		{"unknown field", `{"example": {"clientId": "c", "secret": "s"}}`},
		{"empty name", `{"":` + validProvider + `}`},
		{"no client id", `{"example": {"authUrl": "https://a", "tokenUrl": "https://a", "userInfoUrl": "https://a", "userInfoMethod": "form", "emailPath": "email"}}`},
		{"relative auth url", `{"example": {"clientId": "c", "authUrl": "/authorize", "tokenUrl": "https://a", "userInfoUrl": "https://a", "userInfoMethod": "form", "emailPath": "email"}}`},
		{"bad token url scheme", `{"example": {"clientId": "c", "authUrl": "https://a", "tokenUrl": "ftp://a", "userInfoUrl": "https://a", "userInfoMethod": "form", "emailPath": "email"}}`},
		{"no user info url", `{"example": {"clientId": "c", "authUrl": "https://a", "tokenUrl": "https://a", "userInfoMethod": "form", "emailPath": "email"}}`},
		{"bad user info method", `{"example": {"clientId": "c", "authUrl": "https://a", "tokenUrl": "https://a", "userInfoUrl": "https://a", "userInfoMethod": "bearer", "emailPath": "email"}}`},
		{"no email path", `{"example": {"clientId": "c", "authUrl": "https://a", "tokenUrl": "https://a", "userInfoUrl": "https://a", "userInfoMethod": "form"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var p service.OAuthProviders
			require.Error(t, p.UnmarshalText([]byte(tt.json)))
			require.Nil(t, p)
		})
	}
}
