// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

// Within reports whether every time a line holds, in milliseconds since
// the epoch, lies within [from, to]: a crafted export must not date
// messages ahead of new ones. Absent times (0) pass.
func (l Line) Within(from, to int64) bool {
	in := func(ms int64) bool { return ms == 0 || ms >= from && ms <= to }
	switch {
	case l.Channel != nil:
		return in(l.Channel.DeletedAt)
	case l.Post != nil:
		return l.Post.within(in) && repliesWithin(l.Post.Replies, in)
	case l.DirectPost != nil:
		return l.DirectPost.within(in) && repliesWithin(l.DirectPost.Replies, in)
	}
	return true
}

func (r Reply) within(in func(int64) bool) bool {
	if !in(r.CreateAt) || !in(r.EditAt) {
		return false
	}
	for _, re := range r.Reactions {
		if !in(re.CreateAt) {
			return false
		}
	}
	for _, a := range r.Acknowledgements {
		if !in(a.AcknowledgedAt) {
			return false
		}
	}
	return true
}

func repliesWithin(rs []Reply, in func(int64) bool) bool {
	for _, r := range rs {
		if !r.within(in) {
			return false
		}
	}
	return true
}
