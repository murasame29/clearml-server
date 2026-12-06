// Package scim implements the SCIM 2.0 (RFC 7643, RFC 7644) resources, PATCH and filters on top of the identity service.
package scim

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/model"
)

// Schema URNs.
const (
	SchemaUser         = "urn:ietf:params:scim:schemas:core:2.0:User"
	SchemaGroup        = "urn:ietf:params:scim:schemas:core:2.0:Group"
	SchemaError        = "urn:ietf:params:scim:api:messages:2.0:Error"
	SchemaListResponse = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	SchemaPatchOp      = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	SchemaSPConfig     = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	SchemaResourceType = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	SchemaSchema       = "urn:ietf:params:scim:schemas:core:2.0:Schema"
)

// Error is a SCIM error response (RFC 7644 section 3.12).
type Error struct {
	Status   int
	ScimType string
	Detail   string
}

func (e *Error) Error() string { return e.Detail }

// Body is the JSON body of the error.
func (e *Error) Body() map[string]any {
	body := map[string]any{"schemas": []string{SchemaError}, "status": fmt.Sprint(e.Status), "detail": e.Detail}
	if e.ScimType != "" {
		body["scimType"] = e.ScimType
	}
	return body
}

func badRequest(scimType, format string, args ...any) *Error {
	return &Error{Status: http.StatusBadRequest, ScimType: scimType, Detail: fmt.Sprintf(format, args...)}
}

func notFound(kind, id string) *Error {
	return &Error{Status: http.StatusNotFound, Detail: fmt.Sprintf("%s %s not found", kind, id)}
}

// fromIdentity maps domain errors to SCIM errors; unexpected ones become a 500 without internal detail.
func fromIdentity(kind, id string, err error) error {
	var conflict *identity.ConflictError
	var invalid *identity.InvalidError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, model.ErrNotFound):
		return notFound(kind, id)
	case errors.As(err, &conflict):
		return &Error{Status: http.StatusConflict, ScimType: "uniqueness", Detail: conflict.Error()}
	case errors.As(err, &invalid):
		return badRequest("invalidValue", "%s", invalid.Message)
	}
	return err
}
