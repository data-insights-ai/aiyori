// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package protocol is SCIM 2.0 (RFC 7643, RFC 7644) as identity providers
// speak it: the User and Group resources, the filters and the PATCH
// operations Okta and Microsoft Entra send, Entra's quirks included
// ("False" for false, a value object without a path, value-filtered
// paths), and the protocol's error and list messages. It knows no
// account: the module's httpapi turns resources into identity's and the
// groups module's steps.
package protocol

import (
	"errors"
	"fmt"
)

// The schemas a resource or message names.
const (
	SchemaUser       = "urn:ietf:params:scim:schemas:core:2.0:User"
	SchemaGroup      = "urn:ietf:params:scim:schemas:core:2.0:Group"
	SchemaEnterprise = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
	SchemaList       = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	SchemaPatch      = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	SchemaError      = "urn:ietf:params:scim:api:messages:2.0:Error"
	SchemaConfig     = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	SchemaType       = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	SchemaSchema     = "urn:ietf:params:scim:schemas:core:2.0:Schema"
)

// ContentType is SCIM's media type, which every answer carries.
const ContentType = "application/scim+json"

// The scimType of a 400 or 409 (RFC 7644, section 3.12).
const (
	InvalidFilter = "invalidFilter"
	InvalidPath   = "invalidPath"
	InvalidValue  = "invalidValue"
	InvalidSyntax = "invalidSyntax"
	NoTarget      = "noTarget"
	Uniqueness    = "uniqueness"
	Mutability    = "mutability"
)

// Error is a request the protocol refuses: 400 with its scimType and a
// detail that names fields only.
type Error struct {
	Type, Detail string
}

func (e *Error) Error() string { return "scim: " + e.Type + ": " + e.Detail }

func refuse(kind, format string, args ...any) error {
	return &Error{Type: kind, Detail: fmt.Sprintf(format, args...)}
}

// AsError is err as a refusal of the protocol, if it is one.
func AsError(err error) (*Error, bool) { return errors.AsType[*Error](err) }

// Problem is SCIM's error message (RFC 7644, section 3.12).
func Problem(status int, kind, detail string) map[string]any {
	out := map[string]any{"schemas": []string{SchemaError}, "status": fmt.Sprint(status), "detail": detail}
	if kind != "" {
		out["scimType"] = kind
	}
	return out
}

// List is a ListResponse of one page: total matches, the page's first
// index (from 1) and its resources.
func List(total, startIndex int, resources []map[string]any) map[string]any {
	if resources == nil {
		resources = []map[string]any{}
	}
	return map[string]any{
		"schemas": []string{SchemaList}, "totalResults": total, "startIndex": startIndex,
		"itemsPerPage": len(resources), "Resources": resources,
	}
}
