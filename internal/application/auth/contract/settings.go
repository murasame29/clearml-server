package contract

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Settings holds the auth options that the shared config package does not cover.
type Settings struct {
	TokenSecret                   string `env:"CLEARML__secure__auth__token_secret" envDefault:"Rq8FW84sSqVgq7WvBB_4EzNl9y8z8IGiDXX3C345_a5AZfcwZcwCIA"`
	DefaultExpirationSec          int64  `env:"CLEARML__apiserver__auth__default_expiration_sec" envDefault:"2592000"`
	DeleteMissingAutocreatedUsers bool   `env:"CLEARML__apiserver__auth__delete_missing_autocreated_users" envDefault:"true"`
	MaxExpirationSec              int64  `env:"CLEARML__apiserver__auth__max_expiration_sec" envDefault:"31536000"`
	Environment                   string `env:"CLEARML__env" envDefault:"<unknown>"`
	ServerVersion                 string `env:"CLEARML_SERVER_VERSION" envDefault:"2.4.0"`
	ServerBuild                   string `env:"CLEARML_SERVER_BUILD"`
	MaxDownloadItems              int64  `env:"CLEARML__services__organization__download__max_download_items" envDefault:"50000"`

	CookieHTTPOnly bool   `env:"CLEARML__apiserver__auth__cookies__httponly" envDefault:"true"`
	CookieSecure   bool   `env:"CLEARML__apiserver__auth__cookies__secure" envDefault:"false"`
	CookieDomain   string `env:"CLEARML__apiserver__auth__cookies__domain"`
	CookieSameSite string `env:"CLEARML__apiserver__auth__cookies__samesite" envDefault:"Lax"`
	CookieMaxAge   int64  `env:"CLEARML__apiserver__auth__cookies__max_age" envDefault:"99999999999"`

	FixedUsersEnabled    bool   `env:"CLEARML__apiserver__auth__fixed_users__enabled" envDefault:"false"`
	FixedUsersHashed     bool   `env:"CLEARML__apiserver__auth__fixed_users__pass_hashed" envDefault:"false"`
	FixedUsersJSON       string `env:"CLEARML__apiserver__auth__fixed_users__users"`
	DefaultCompany       string `env:"CLEARML_API_DEFAULT_COMPANY" envDefault:"d1bd92a3b039400cbafc60a7a5b1e52b"`
	GuestEnabled         bool   `env:"CLEARML__services__auth__fixed_users__guest__enabled" envDefault:"false"`
	GuestUsername        string `env:"CLEARML__services__auth__fixed_users__guest__username" envDefault:"guest"`
	GuestPassword        string `env:"CLEARML__services__auth__fixed_users__guest__password" envDefault:"guest"`
	GuestName            string `env:"CLEARML__services__auth__fixed_users__guest__name" envDefault:"Guest"`
	GuestCompany         string `env:"CLEARML__services__auth__fixed_users__guest__default_company" envDefault:"025315a9321f49f8be07f5ac48fbcf92"`
	GuestAllowEndpoints  string `env:"CLEARML__services__auth__fixed_users__guest__allow_endpoints" envDefault:"auth.login"`
	ProtectedCredentials string `env:"CLEARML__secure__credentials_names" envDefault:"apiserver,fileserver,webserver,services_agent,tests"`
}

// FixedUser is a login user defined in configuration.
type FixedUser struct {
	Username string
	Password string
	Name     string
	Company  string
	ID       string
	Email    string
	Role     string
	IsGuest  bool
}

func NewFixedUser(username, password, name, company string, guest bool) FixedUser {
	sum := md5.Sum([]byte(company + ":" + username))
	id := hex.EncodeToString(sum[:])
	role := RoleUser
	if guest {
		role = RoleGuest
	}
	return FixedUser{
		Username: username, Password: password, Name: name, Company: company,
		ID: id, Email: id + "@example.com", Role: role, IsGuest: guest,
	}
}

// FixedUsers returns the configured fixed users (guest first when enabled).
func (s Settings) FixedUsers() ([]FixedUser, error) {
	if !s.FixedUsersEnabled {
		return nil, nil
	}
	var raw []struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Name     string `json:"name"`
		Company  string `json:"company"`
	}
	if strings.TrimSpace(s.FixedUsersJSON) != "" {
		if err := json.Unmarshal([]byte(s.FixedUsersJSON), &raw); err != nil {
			return nil, fmt.Errorf("parse fixed users: %w", err)
		}
	}
	var users []FixedUser
	if guest := s.GuestUser(); guest != nil {
		users = append(users, *guest)
	}
	seen := map[string]bool{}
	for _, item := range raw {
		company := item.Company
		if company == "" {
			company = s.DefaultCompany
		}
		if seen[item.Username] {
			return nil, fmt.Errorf("duplicate user names found in fixed users configuration")
		}
		seen[item.Username] = true
		users = append(users, NewFixedUser(item.Username, item.Password, item.Name, company, false))
	}
	return users, nil
}

// GuestUser returns the guest fixed user, or nil when guest mode is off.
func (s Settings) GuestUser() *FixedUser {
	if !s.FixedUsersEnabled || !s.GuestEnabled {
		return nil
	}
	u := NewFixedUser(s.GuestUsername, s.GuestPassword, s.GuestName, s.GuestCompany, true)
	return &u
}

// IsGuestEndpoint reports whether guest credentials may call service.action.
func (s Settings) IsGuestEndpoint(name string) bool {
	for ep := range strings.SplitSeq(s.GuestAllowEndpoints, ",") {
		if strings.TrimSpace(ep) == name {
			return true
		}
	}
	return false
}

// IsProtectedUser reports whether credentials of the user must not be managed through the API.
func (s Settings) IsProtectedUser(userID string) bool {
	id := strings.Trim(userID, "_")
	for name := range strings.SplitSeq(s.ProtectedCredentials, ",") {
		if strings.TrimSpace(name) == id {
			return true
		}
	}
	return false
}
