// Package privacy masks selected credentials in model requests. The mapping is
// scoped to one request and is never written to disk.
package privacy

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"sort"
	"strings"
)

const Prefix = "{{EA_SECRET_"

var tokenPattern = regexp.MustCompile(`\{\{EA_SECRET_[0-9a-f]{32}\}\}`)
var patterns = []*regexp.Regexp{
	regexp.MustCompile(`(?s)-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----.*?-----END (?:[A-Z0-9 ]+ )?PRIVATE KEY-----`),
	regexp.MustCompile(`\b(?:sk-[A-Za-z0-9._-]{12,}|gh[pousr]_[A-Za-z0-9_]{12,}|github_pat_[A-Za-z0-9_]{12,}|xox[baprs]-[A-Za-z0-9-]{12,}|AKIA[0-9A-Z]{16})\b`),
	regexp.MustCompile(`(?i)\bBearer\s+([A-Za-z0-9._~+/=-]{8,})`),
}
var ErrUnresolved = errors.New("privacy: unresolved or invalid masking placeholder")

type Session struct {
	values    map[string]string
	originals map[string]string
}

func NewSession() *Session {
	return &Session{values: map[string]string{}, originals: map[string]string{}}
}
func (s *Session) Mask(text string) (string, error) {
	type span struct{ start, end int }
	var spans []span
	for _, p := range patterns {
		for _, m := range p.FindAllStringSubmatchIndex(text, -1) {
			if len(m) > 3 && m[2] >= 0 {
				spans = append(spans, span{m[2], m[3]})
			} else {
				spans = append(spans, span{m[0], m[1]})
			}
		}
	}
	for value := range s.originals {
		for at := 0; at < len(text); {
			i := strings.Index(text[at:], value)
			if i < 0 {
				break
			}
			i += at
			spans = append(spans, span{i, i + len(value)})
			at = i + len(value)
		}
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end > spans[j].end
	})
	var out strings.Builder
	pos := 0
	for _, v := range spans {
		if v.start < pos {
			continue
		}
		value := text[v.start:v.end]
		p, ok := s.originals[value]
		if !ok {
			if len(s.values) >= 512 || len(value) > 32768 {
				return "", errors.New("privacy: masking capacity exceeded")
			}
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				return "", err
			}
			p = Prefix + hex.EncodeToString(b[:]) + "}}"
			s.values[p] = value
			s.originals[value] = p
		}
		out.WriteString(text[pos:v.start])
		out.WriteString(p)
		pos = v.end
	}
	out.WriteString(text[pos:])
	return out.String(), nil
}

// Restore rejects unknown placeholders rather than passing them to a tool or history.
func (s *Session) Restore(text string) (string, error) {
	var failure bool
	out := tokenPattern.ReplaceAllStringFunc(text, func(token string) string {
		v, ok := s.values[token]
		if !ok {
			failure = true
			return ""
		}
		return v
	})
	if failure || strings.Contains(out, Prefix) {
		return "", ErrUnresolved
	}
	return out, nil
}
