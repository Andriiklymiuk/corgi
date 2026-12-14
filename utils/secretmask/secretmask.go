package secretmask

import "regexp"

const Mask = "****"

var keyShapes = regexp.MustCompile(`\b(?:` +
	`sk-ant-[A-Za-z0-9_-]{16,}` +
	`|sk-(?:proj-)?[A-Za-z0-9_-]{20,}` +
	`|gh[pousr]_[A-Za-z0-9]{30,}` +
	`|github_pat_[A-Za-z0-9_]{30,}` +
	`|glpat-[A-Za-z0-9_-]{16,}` +
	`|xox[abpsr]-[A-Za-z0-9-]{10,}` +
	`|AIza[A-Za-z0-9_-]{35}` +
	`|AKIA[0-9A-Z]{16}` +
	`|lin_api_[A-Za-z0-9]{20,}` +
	`|[0-9]{8,10}:AA[A-Za-z0-9_-]{33}` +
	`|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+` +
	`)`)

var urlCredentials = regexp.MustCompile(`([a-z][a-z0-9+.-]*://[^/\s:@]*:)([^@/\s]{3,})(@)`)

// Keys masks what has the shape of a known vendor key, and nothing else, so it is safe on text a person reads.
func Keys(s string) string {
	s = keyShapes.ReplaceAllString(s, Mask)
	return urlCredentials.ReplaceAllString(s, "${1}"+Mask+"${3}")
}
