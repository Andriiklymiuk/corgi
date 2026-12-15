package daemon

import (
	"regexp"
	"strings"

	"andriiklymiuk/corgi/utils/agent/watch"
)

func (s WatchSpec) mutes(e watch.Event) bool {
	for _, k := range s.MuteKinds {
		if strings.EqualFold(strings.TrimSpace(k), string(e.Kind)) {
			return true
		}
	}
	return false
}

var handledReasons = []string{itIsPrefix, nothingToReview, alreadyAnswered, alreadyReviewed}

func handledAlready(note string) bool {
	note = strings.Trim(strings.TrimSpace(note), "()")
	why, skipped := strings.CutPrefix(note, notStartedPrefix)
	if !skipped {
		return false
	}
	for _, reason := range handledReasons {
		if strings.HasPrefix(why, reason) {
			return true
		}
	}
	return false
}

var leadingMention = regexp.MustCompile(`^@([\p{L}\p{N}._-]+)`)

// A message that names me is a mention, so a leading name here is another person's.
func toSomeoneElse(e watch.Event) bool {
	if e.Kind != watch.KindChatMessage {
		return false
	}
	said := e.Body
	if i := strings.LastIndex(said, "\n\n"); strings.HasPrefix(said, "In reply to ") && i >= 0 {
		said = said[i:]
	}
	m := leadingMention.FindStringSubmatch(strings.TrimSpace(said))
	if m == nil {
		return false
	}
	switch strings.ToLower(m[1]) {
	case "here", "channel", "everyone":
		return false
	}
	return true
}

func quietDigest(spec WatchSpec, e watch.Event, headline string) bool {
	kind := firstNonEmpty(routineFor(spec, e).Kind, e.Title)
	return strings.EqualFold(kind, "digest") && quietWord.MatchString(headline)
}

var quietWord = regexp.MustCompile(`(?i)^quiet\b`)
