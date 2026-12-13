// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

// Metadata is what Mattermost keeps of a post besides its text: its
// priority, on a thread's first post.
type Metadata struct {
	Priority *Priority `json:"priority"`
}

// Priority is a post's priority: "important", "urgent" or empty for
// standard, and whether it asks to be acknowledged.
type Priority struct {
	Priority     string `json:"priority"`
	RequestedAck bool   `json:"requested_ack"`
}

// Acknowledgement is one person's acknowledgement of a post, by
// Mattermost's name.
type Acknowledgement struct {
	User           string `json:"user"`
	AcknowledgedAt int64  `json:"acknowledged_at"`
}

// acknowledgers are the names of who acknowledged the post.
func (r Reply) acknowledgers() []string {
	out := make([]string, len(r.Acknowledgements))
	for i, a := range r.Acknowledgements {
		out[i] = a.User
	}
	return out
}
