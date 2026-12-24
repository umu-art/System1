package oauth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
)

type UserInfoMethod string

const (
	UserInfoHeader UserInfoMethod = "header"
	UserInfoForm   UserInfoMethod = "form"
)

type Provider struct {
	ClientID       string         `json:"clientId"`
	AuthURL        string         `json:"authUrl"`
	TokenURL       string         `json:"tokenUrl"`
	UserInfoURL    string         `json:"userInfoUrl"`
	UserInfoMethod UserInfoMethod `json:"userInfoMethod"`
	Scope          string         `json:"scope"`
	// Пути к полям в ответе провайдера через точку.
	EmailPath            string `json:"emailPath"`
	FirstNamePath        string `json:"firstNamePath"`
	LastNamePath         string `json:"lastNamePath"`
	TokenWithDeviceID    bool   `json:"tokenWithDeviceId"`
	TokenWithRedirectURI bool   `json:"tokenWithRedirectUri"`
}

type Providers map[string]Provider

func (p *Providers) UnmarshalText(text []byte) error {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	var providers map[string]Provider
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

func (p Provider) validate(name string) error {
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
