// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package smtp

import (
	"errors"
	"net/textproto"
	"strings"
)

// refused is a permanent answer to RCPT TO about the mailbox: the
// address, not the server, is the problem. That is an enhanced status
// 5.1.x (RFC 3463: the address), or 550, 551 or 553 without one of
// 5.7.x. A 5.7.x (relaying denied, policy) or 530 (authentication
// required) is the server's configuration: failed, tried again and seen
// by MailFailing.
func refused(err error) bool {
	var answer *textproto.Error
	if !errors.As(err, &answer) {
		return false
	}
	switch status := enhanced(answer.Msg); {
	case strings.HasPrefix(status, "5.1."):
		return true
	case strings.HasPrefix(status, "5.7."):
		return false
	}
	return answer.Code == 550 || answer.Code == 551 || answer.Code == 553
}

// enhanced is the enhanced status code (RFC 3463) that starts a reply's
// text, "" without one.
func enhanced(msg string) string {
	status, _, _ := strings.Cut(strings.TrimSpace(msg), " ")
	class, rest, ok := strings.Cut(status, ".")
	if !ok || len(class) != 1 || strings.Count(rest, ".") != 1 {
		return ""
	}
	return status
}
