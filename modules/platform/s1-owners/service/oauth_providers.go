package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
)

// UserInfoMethod — как запрашивать данные владельца у провайдера.
type UserInfoMethod string

const (
	// UserInfoHeader — GET с токеном в заголовке Authorization: OAuth.
	UserInfoHeader UserInfoMethod = "header"
	// UserInfoForm — POST формой с client_id и access_token.
	UserInfoForm UserInfoMethod = "form"
)

// OAuthProvider описывает, как входить через одного провайдера OAuth с PKCE.
type OAuthProvider struct {
	ClientID       string         `json:"clientId"`
	AuthURL        string         `json:"authUrl"`
	TokenURL       string         `json:"tokenUrl"`
	UserInfoURL    string         `json:"userInfoUrl"`
	UserInfoMethod UserInfoMethod `json:"userInfoMethod"`
	// Scope передаётся провайдеру, только если он не пустой.
	Scope string `json:"scope"`
	// EmailPath, FirstNamePath и LastNamePath — пути к полям в ответе провайдера через точку.
	EmailPath     string `json:"emailPath"`
	FirstNamePath string `json:"firstNamePath"`
	LastNamePath  string `json:"lastNamePath"`
	// TokenWithDeviceID передаёт при обмене кода device_id и state из ответа провайдера.
	TokenWithDeviceID bool `json:"tokenWithDeviceId"`
	// TokenWithRedirectURI передаёт при обмене кода redirect_uri.
	TokenWithRedirectURI bool `json:"tokenWithRedirectUri"`
}

// OAuthProviders — провайдеры OAuth по имени, которое стоит в пути входа.
type OAuthProviders map[string]OAuthProvider

// UnmarshalText разбирает провайдеров из JSON и проверяет, что у каждого заданы все нужные поля.
func (p *OAuthProviders) UnmarshalText(text []byte) error {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	var providers map[string]OAuthProvider
	if err := dec.Decode(&providers); err != nil {
		return fmt.Errorf("parse oauth providers: %w", err)
	}
	if len(providers) == 0 {
		return errors.New("oauth providers: no providers")
	}
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := providers[name].validate(name); err != nil {
			return err
		}
	}
	*p = providers
	return nil
}

func (p OAuthProvider) validate(name string) error {
	if name == "" {
		return errors.New("oauth providers: empty provider name")
	}
	if p.ClientID == "" {
		return fmt.Errorf("oauth provider %s: clientId is required", name)
	}
	urls := []struct{ field, value string }{
		{"authUrl", p.AuthURL},
		{"tokenUrl", p.TokenURL},
		{"userInfoUrl", p.UserInfoURL},
	}
	for _, f := range urls {
		u, err := url.Parse(f.value)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return fmt.Errorf("oauth provider %s: %s must be an absolute http(s) URL", name, f.field)
		}
	}
	if p.UserInfoMethod != UserInfoHeader && p.UserInfoMethod != UserInfoForm {
		return fmt.Errorf("oauth provider %s: userInfoMethod must be %q or %q", name, UserInfoHeader, UserInfoForm)
	}
	if p.EmailPath == "" {
		return fmt.Errorf("oauth provider %s: emailPath is required", name)
	}
	return nil
}
