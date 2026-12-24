// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/contextutil"
	"github.com/oapi-codegen/runtime/types"
)

// ProblemTypeBase is where the problem types are documented
// (docs/reference/problems.md); a type's URI is it with the type's name.
// It names the published repository, so a type is the same string on
// every host and of every release.
const ProblemTypeBase = "https://github.com/data-insights-ai/aiyori/blob/main/docs/reference/problems.md#"

// requestIDHeader is the response header rho-kit's request id middleware
// sets before any handler runs.
const requestIDHeader = "X-Request-Id"

// ProblemType is a kind of error the API answers: its name in the URI of
// the problem's type, its status and its title, which stay the same for
// every problem of the type (RFC 9457). A client decides by the type, not
// by the detail's text.
type ProblemType struct {
	Name   string
	Status int
	Title  string
}

// The problem types. A new one is documented in docs/reference/problems.md
// (TestEveryProblemTypeIsDocumented).
var (
	ProblemInvalidRequest  = ProblemType{"invalid-request", http.StatusBadRequest, "Invalid request"}
	ProblemUnauthenticated = ProblemType{"unauthenticated", http.StatusUnauthorized, "Unauthenticated"}
	ProblemForbidden       = ProblemType{"forbidden", http.StatusForbidden, "Forbidden"}
	// ProblemSignInAgain is a change that needs a sign-in within the last
	// minutes (a key, a role, the sign-on): the person signs in again.
	ProblemSignInAgain   = ProblemType{"sign-in-again", http.StatusForbidden, "Sign in again"}
	ProblemNotFound      = ProblemType{"not-found", http.StatusNotFound, "Not found"}
	ProblemTimeout       = ProblemType{"timeout", http.StatusRequestTimeout, "Timeout"}
	ProblemConflict      = ProblemType{"conflict", http.StatusConflict, "Conflict"}
	ProblemGone          = ProblemType{"gone", http.StatusGone, "Gone"}
	ProblemTooLarge      = ProblemType{"too-large", http.StatusRequestEntityTooLarge, "Too large"}
	ProblemUnprocessable = ProblemType{"unprocessable", http.StatusUnprocessableEntity, "Unprocessable"}
	ProblemRateLimited   = ProblemType{"rate-limited", http.StatusTooManyRequests, "Rate limited"}
	ProblemInternal      = ProblemType{"internal", http.StatusInternalServerError, "Internal error"}
	ProblemUpstream      = ProblemType{"upstream", http.StatusBadGateway, "Upstream failed"}
	ProblemUnavailable   = ProblemType{"unavailable", http.StatusServiceUnavailable, "Unavailable"}
	ProblemStorageFull   = ProblemType{"storage-full", http.StatusInsufficientStorage, "Storage full"}
	// ProblemIdempotencyInFlight is a request whose Idempotency-Key a
	// request still being answered holds: retry it later.
	ProblemIdempotencyInFlight = ProblemType{"idempotency-key-in-flight", http.StatusConflict, "Idempotency key in flight"}
	// ProblemIdempotencyReused is an Idempotency-Key used before for a
	// different request.
	ProblemIdempotencyReused = ProblemType{"idempotency-key-reused", http.StatusUnprocessableEntity, "Idempotency key reused"}
	// ProblemMessageDeleted is a retry whose first request posted a message
	// that has since been deleted or removed by retention: the key keeps
	// this answer, with the message's id, not its text.
	ProblemMessageDeleted = ProblemType{"message-deleted", http.StatusGone, "Message deleted"}
	// ProblemMessageEdited is a retry whose first request posted a message
	// that has since been edited: the key keeps this answer, with the
	// message's id, not the text it had then. Gone, as the first answer
	// is, so that a client does not post the message again.
	ProblemMessageEdited = ProblemType{"message-edited", http.StatusGone, "Message edited"}
	// ProblemCreatedGone is a retry whose first request created something
	// that is gone since, or that the caller may no longer read: the key
	// keeps only its id, and the replay reads it again (ADR 0033).
	ProblemCreatedGone = ProblemType{"created-gone", http.StatusGone, "Created and gone"}
	// ProblemCreatedUnreadable is a retry whose first request created
	// something by a caller whose rights do not take in reading it: the
	// replay answers its id, as the first answer did, and no more.
	ProblemCreatedUnreadable = ProblemType{"created-unreadable", http.StatusForbidden, "Created, not readable"}
	// ProblemNameTaken is a name another resource of its place has: the
	// client asks for another name and keeps the rest of the request.
	ProblemNameTaken = ProblemType{"name-taken", http.StatusConflict, "Name taken"}
	// ProblemVersionStale is a change of a resource that changed since the
	// version the request names: the client reads it again.
	ProblemVersionStale = ProblemType{"version-stale", http.StatusConflict, "Version stale"}
	// ProblemDocumentBehind is a commit made too many versions back, or a
	// read after a version whose commits are gone: the client fetches what
	// it can, moves its own steps and sends again, or reads the document
	// anew.
	ProblemDocumentBehind = ProblemType{"document-behind", http.StatusConflict, "Document behind"}
	// ProblemDocumentUnsettled is a commit to an encrypted conversation's
	// document while members' devices hold different texts of it: somebody
	// chooses one first.
	ProblemDocumentUnsettled = ProblemType{"document-unsettled", http.StatusConflict, "Document unsettled"}
	// ProblemStaleEpoch is something sealed in an epoch the conversation's
	// group left, or while a removed member is still in it: the device
	// processes the group's commits and seals it again.
	ProblemStaleEpoch = ProblemType{"stale-epoch", http.StatusConflict, "Stale epoch"}
	// ProblemDocumentOutdated is a commit of a client whose schema is older
	// than the server's: it reloads.
	ProblemDocumentOutdated = ProblemType{"document-outdated", http.StatusConflict, "Document schema outdated"}
	// ProblemDocumentNewer is a document, or a commit, of a later release.
	ProblemDocumentNewer = ProblemType{"document-newer", http.StatusConflict, "Document newer"}
	// ProblemDataSetAgreement is a data set that calls a tool with each
	// reader's own connection, before the caller agreed to that tool with
	// these arguments.
	ProblemDataSetAgreement = ProblemType{"data-set-agreement", http.StatusConflict, "Agreement needed"}
	// ProblemDataSetConnection is one whose tool reads an account the caller
	// has not connected.
	ProblemDataSetConnection = ProblemType{"data-set-connection", http.StatusConflict, "Not connected"}
	// ProblemDocumentBlocksChanged is an edit, an accepted suggestion or an
	// undo that names blocks which read otherwise by now; the detail names
	// them.
	ProblemDocumentBlocksChanged = ProblemType{"document-blocks-changed", http.StatusConflict, "Document blocks changed"}
	// ProblemSwitchedOff is an operation of a module an admin or the
	// operator switched off (listSwitches): retry once it is on again.
	ProblemSwitchedOff = ProblemType{"switched-off", http.StatusServiceUnavailable, "Switched off"}
	// ProblemWrongRuntime is an operation of one runtime asked of an agent
	// of the other (ADR 0040): a hosted agent's versions of an external
	// one, an external agent's keys of a hosted one.
	ProblemWrongRuntime = ProblemType{"wrong-runtime", http.StatusConflict, "Wrong runtime"}
)

// ProblemTypes are every problem type, for the handbook's check.
func ProblemTypes() []ProblemType {
	return append(CoreProblemTypes(), ProblemNameTaken, ProblemVersionStale, ProblemDocumentBehind, ProblemDocumentOutdated, ProblemDocumentNewer,
		ProblemDocumentUnsettled, ProblemStaleEpoch, ProblemDataSetAgreement, ProblemDataSetConnection, ProblemDocumentBlocksChanged)
}

// SharedProblemTypes mean the same for every module's resources, so any
// module declares them; every other type is one module's.
func SharedProblemTypes() []ProblemType { return []ProblemType{ProblemVersionStale} }

// CoreProblemTypes are the types the core answers with; a module declares
// none of them for its errors (module.Provides.Types), only the others.
func CoreProblemTypes() []ProblemType {
	return []ProblemType{
		ProblemInvalidRequest, ProblemUnauthenticated, ProblemForbidden, ProblemSignInAgain, ProblemNotFound,
		ProblemTimeout, ProblemConflict, ProblemGone, ProblemTooLarge, ProblemUnprocessable, ProblemRateLimited,
		ProblemInternal, ProblemUpstream, ProblemUnavailable, ProblemStorageFull,
		ProblemIdempotencyInFlight, ProblemIdempotencyReused, ProblemMessageDeleted, ProblemMessageEdited,
		ProblemCreatedGone, ProblemCreatedUnreadable, ProblemSwitchedOff, ProblemWrongRuntime,
	}
}

// byStatus is the general type of each status the API answers with.
var byStatus = func() map[int]ProblemType {
	out := map[int]ProblemType{}
	for _, t := range []ProblemType{
		ProblemInvalidRequest, ProblemUnauthenticated, ProblemForbidden, ProblemNotFound, ProblemTimeout, ProblemConflict,
		ProblemGone, ProblemTooLarge, ProblemUnprocessable, ProblemRateLimited, ProblemInternal, ProblemUpstream,
		ProblemUnavailable, ProblemStorageFull,
	} {
		out[t.Status] = t
	}
	return out
}()

// StatusProblem is the general type of a status: an error that has no
// type of its own. A status without one says no more than the status
// (about:blank, RFC 9457).
func StatusProblem(status int) ProblemType {
	if t, ok := byStatus[status]; ok {
		return t
	}
	return ProblemType{Status: status, Title: http.StatusText(status)}
}

// URI is the problem's type member.
func (t ProblemType) URI() string {
	if t.Name == "" {
		return "about:blank"
	}
	return ProblemTypeBase + t.Name
}

// Problem is a problem of the type for the request of ctx: detail when
// set, the request's id as its instance.
func (t ProblemType) Problem(ctx context.Context, detail string) Problem {
	return t.problem(contextutil.RequestID(ctx), detail)
}

func (t ProblemType) problem(requestID, detail string) Problem {
	p := Problem{Type: t.URI(), Title: t.Title, Status: t.Status}
	if detail != "" {
		p.Detail = &detail
	}
	if requestID != "" {
		p.Instance = &requestID
	}
	return p
}

// MessageGone is the 410 of a retry once the message its key posted is
// edited or deleted (ProblemMessageEdited, ProblemMessageDeleted): the
// message's id, which tells the client that the message was posted, and no
// text and no instance, as the request it answers may be a later one.
func (t ProblemType) MessageGone(message uuid.UUID) MessageGoneProblem {
	detail := "the message this key posted was deleted"
	if t == ProblemMessageEdited {
		detail = "the message this key posted was edited since"
	}
	return MessageGoneProblem{Type: t.URI(), Title: t.Title, Status: t.Status, Detail: &detail, MessageId: types.UUID(message)}
}

// WriteProblem answers with an RFC 9457 problem of the type and, when
// set, detail; its instance is the request's id, which the request id
// middleware set on the answer before any handler ran.
func WriteProblem(w http.ResponseWriter, t ProblemType, detail string) {
	p := t.problem(w.Header().Get(requestIDHeader), detail)
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(t.Status)
	_ = json.MarshalWrite(w, p) // the status is sent; a broken connection has no one to tell
}
