package auth

import (
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/model"
)

func ErrorResponse(err error) *model.Response { return contract.ErrorResponse(err) }

func String(data map[string]any, key string) (string, bool, error) {
	return contract.String(data, key)
}

func RequiredString(data map[string]any, key string) (string, error) {
	return contract.RequiredString(data, key)
}

func Int(data map[string]any, key string) (int64, bool, error) {
	return contract.Int(data, key)
}

func StringList(data map[string]any, key string) ([]string, bool, error) {
	return contract.StringList(data, key)
}
