// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import "context"

// Side is the cheaper way to find the people of a conversation who hold
// a setting: its members, whose settings are then read, or the people who
// hold the setting, of whom its members are then kept.
type Side int

// The sides SmallerSide reports.
const (
	// SideNone: one side is empty, so nobody in the conversation holds it.
	SideNone Side = iota
	// SideMembers: the conversation's members are fewer.
	SideMembers
	// SideHolders: the people who hold the setting are fewer.
	SideHolders
)

// sideProbes are how far SmallerSide counts each side before it counts
// further: a side smaller than a probe is known exactly and is taken.
var sideProbes = [...]int{64, 4096}

// Counter counts one side, no further than most.
type Counter func(ctx context.Context, most int) (int, error)

// SmallerSide reports which of a conversation's members and the people
// who hold a setting are fewer. Every message asks, so neither side is
// counted further than a probe: a direct message costs its two people
// however many hold the setting, and a channel of thousands the few who
// hold it. When both reach the last probe, which is smaller is unknown,
// so it is the members, bounded by the conversation's size, never by
// how many people hold the setting.
func SmallerSide(ctx context.Context, members, holders Counter) (Side, error) {
	for _, most := range sideProbes {
		m, err := members(ctx, most)
		if err != nil || m == 0 {
			return SideNone, err
		}
		h, err := holders(ctx, most)
		if err != nil || h == 0 {
			return SideNone, err
		}
		// A side under the probe is known exactly, and a side at it is at
		// least as large, so the smaller of the two is the smaller side.
		if m < most || h < most {
			if m <= h {
				return SideMembers, nil
			}
			return SideHolders, nil
		}
	}
	return SideMembers, nil
}
