package auth

import (
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
)

func NewClientID() (string, error) { return contract.NewClientID() }

func NewSecretKey() (string, error) { return contract.NewSecretKey() }
