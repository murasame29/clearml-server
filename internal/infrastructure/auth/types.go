package auth

import (
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
)

const (
	RoleSystem    = contract.RoleSystem
	RoleRoot      = contract.RoleRoot
	RoleAdmin     = contract.RoleAdmin
	RoleSuperuser = contract.RoleSuperuser
	RoleUser      = contract.RoleUser
	RoleAnnotator = contract.RoleAnnotator
	RoleGuest     = contract.RoleGuest
)

func AllRoles() []string { return contract.AllRoles() }

func IsSystemRole(role string) bool { return contract.IsSystemRole(role) }

func IsValidRole(role string) bool { return contract.IsValidRole(role) }

func IsCompanyRole(role string) bool { return contract.IsCompanyRole(role) }

type (
	Credential       = contract.Credential
	User             = contract.User
	Company          = contract.Company
	BackendUser      = contract.BackendUser
	UserStore        = contract.UserStore
	CompanyStore     = contract.CompanyStore
	ListQuery        = contract.ListQuery
	BackendUserStore = contract.BackendUserStore
	RevocationStore  = contract.RevocationStore
	TokenIdentity    = contract.TokenIdentity
)
