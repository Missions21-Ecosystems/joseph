package domain

import (
	"regexp"
	"strings"
)

// Clip puts s on one line and shortens it to n characters.
func Clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// ClipText shortens s to n characters and keeps its lines.
func ClipText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "\n… (cut here)"
	}
	return s
}

var markdown = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`\[([^\]]+)\]\([^)\s]*\)?`), "$1"},
	{regexp.MustCompile("\\*\\*|__|`+"), ""},
	{regexp.MustCompile(`\|[\s:|-]*\|`), "|"},
	{regexp.MustCompile(`(^|\s)(#{1,6}|[-*>])\s`), "$1"},
	{regexp.MustCompile(`\s*\|\s*`), " · "},
}

// PlainText takes the Markdown marks out of a one-line excerpt.
func PlainText(s string) string {
	for _, m := range markdown {
		s = m.re.ReplaceAllString(s, m.with)
	}
	return strings.Trim(strings.Join(strings.Fields(s), " "), " ·")
}

const masked = "•••"

var secrets = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|$)`), masked},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[a-z0-9._~+/=-]{8,}`), "$1 " + masked},
	{regexp.MustCompile(`(://[^/\s:@]*:)[^/\s@]+@`), "${1}" + masked + "@"},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]*)?`), masked},
	{regexp.MustCompile(`\b(sk|pk|rk|whsec|xkeysib|xox[a-z]|gh[pousr]|github_pat|glpat)[-_][A-Za-z0-9_-]{12,}`), masked},
	{regexp.MustCompile(`\bAKIA[A-Z0-9]{16}\b`), masked},
	// name=value and name: value, where the name says it's a secret.
	{regexp.MustCompile(`(?i)([a-z0-9_-]*(?:password|passwd|_pass|passphrase|secret|token|api[_-]?key|private[_-]?key)["']?\s*[=:]\s*)("[^"]*"|'[^']*'|[^\s"'&;|]+)`), "${1}" + masked},
	{regexp.MustCompile(`(?i)(--?(?:password|passwd|secret|token|api-key)\s+)("[^"]*"|'[^']*'|[^\s"']+)`), "${1}" + masked},
}

// Mask hides text that looks like a credential. It is a safety net, not a
// guarantee: a secret with no recognisable shape still gets through.
func Mask(s string) string {
	for _, p := range secrets {
		s = p.re.ReplaceAllString(s, p.with)
	}
	return s
}

var openTag = regexp.MustCompile(`<([a-z]+(?:[-_][a-z]+)+)(\s[^<>]*)?>`)

// CleanPrompt drops the blocks Claude Code and its editor extensions wrap
// around what a person typed, such as <ide_opened_file>…</ide_opened_file>.
// The result is empty when nothing was typed: a background task reporting
// back, for example. Only names with a dash or underscore count, so HTML in a
// prompt is left alone.
func CleanPrompt(s string) string {
	pasted := false
	for from := 0; ; {
		m := openTag.FindStringSubmatchIndex(s[from:])
		if m == nil {
			break
		}
		start, bodyStart := from+m[0], from+m[1]
		name := s[from+m[2] : from+m[3]]
		end := strings.Index(s[bodyStart:], "</"+name)
		if end < 0 {
			from = bodyStart // never closed: not a wrapper
			continue
		}
		rest := s[bodyStart+end:]
		gt := strings.IndexByte(rest, '>')
		if gt < 0 {
			break
		}
		pasted = pasted || name == "pasted_content"
		s = s[:start] + " " + rest[gt+1:]
		from = start
	}
	s = strings.TrimSpace(s)
	if s == "" && pasted {
		return "(pasted text)"
	}
	return s
}
