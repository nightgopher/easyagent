package privacy

import (
	"encoding/json"
	"strings"
)

// Restorer handles tokens split across stream chunks; jsonFragment escapes the
// original for insertion inside a JSON string.
type Restorer struct {
	session      *Session
	pending      string
	jsonFragment bool
}

func (s *Session) Stream(jsonFragment bool) *Restorer {
	return &Restorer{session: s, jsonFragment: jsonFragment}
}
func (r *Restorer) Write(chunk string) (string, error) {
	r.pending += chunk
	var out strings.Builder
	for len(r.pending) > 0 {
		i := strings.Index(r.pending, Prefix)
		if i < 0 {
			keep := 0
			for n := 1; n < len(Prefix) && n <= len(r.pending); n++ {
				if strings.HasSuffix(r.pending, Prefix[:n]) {
					keep = n
				}
			}
			out.WriteString(r.pending[:len(r.pending)-keep])
			r.pending = r.pending[len(r.pending)-keep:]
			break
		}
		out.WriteString(r.pending[:i])
		r.pending = r.pending[i:]
		end := strings.Index(r.pending, "}}")
		if end < 0 {
			if len(r.pending) > len(Prefix)+64 {
				return "", ErrUnresolved
			}
			break
		}
		token := r.pending[:end+2]
		value, ok := r.session.values[token]
		if !ok {
			return "", ErrUnresolved
		}
		if r.jsonFragment {
			encoded, _ := json.Marshal(value)
			out.Write(encoded[1 : len(encoded)-1])
		} else {
			out.WriteString(value)
		}
		r.pending = r.pending[end+2:]
	}
	return out.String(), nil
}
func (r *Restorer) Finish() (string, error) {
	if strings.Contains(r.pending, Prefix) || strings.HasPrefix(Prefix, r.pending) && r.pending != "" {
		return "", ErrUnresolved
	}
	v := r.pending
	r.pending = ""
	return v, nil
}
