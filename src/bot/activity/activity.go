// Package activity decides whether a player has gone quiet — the ❄️ in
// the panel and the cutoff for the bot's reminder pings, shared so the two
// never disagree.
package activity

import "time"

// SilentAfter: a player with no profile and no report this long says
// nothing useful about their current state, and pinging someone who's been
// gone a week is just noise.
const SilentAfter = 7 * 24 * time.Hour

// Last is the player's latest sign of life: their last profile, their last
// report, or a manager thawing them by hand (model.User.ThawedAt) —
// whichever came last. nil moments are skipped.
func Last(profileAt time.Time, others ...*time.Time) time.Time {
	last := profileAt
	for _, moment := range others {
		if (moment != nil && moment.After(last)) {
			last = *moment
		}
	}

	return last
}

// IsSilent reports whether the player has been quiet longer than
// SilentAfter as of now.
func IsSilent(last time.Time, now time.Time) bool {
	return now.Sub(last) > SilentAfter
}
