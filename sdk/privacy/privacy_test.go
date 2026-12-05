package privacy

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMaskAndSplitRestore(t *testing.T) {
	s := NewSession()
	original := "sk-abcdefghijklmnop"
	masked, err := s.Mask("key " + original + " email a@b.com 13800138000")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(masked, original) || !strings.Contains(masked, "a@b.com 13800138000") {
		t.Fatal(masked)
	}
	r := s.Stream(false)
	var out string
	for _, c := range masked {
		part, err := r.Write(string(c))
		if err != nil {
			t.Fatal(err)
		}
		out += part
	}
	tail, err := r.Finish()
	if err != nil {
		t.Fatal(err)
	}
	out += tail
	if out != "key "+original+" email a@b.com 13800138000" {
		t.Fatal(out)
	}
}
func TestUnknownTokenFailsClosed(t *testing.T) {
	s := NewSession()
	if _, err := s.Restore(Prefix + strings.Repeat("a", 32) + "}}"); err == nil {
		t.Fatal("unknown token accepted")
	}
	r := s.Stream(true)
	if _, err := r.Write(Prefix + "bad}}"); err == nil {
		t.Fatal("unknown token accepted")
	}
}

func TestJSONStreamRestoresWithEscaping(t *testing.T) {
	s := NewSession()
	key := "-----BEGIN PRIVATE KEY-----\nline\"with\\slashes\n-----END PRIVATE KEY-----"
	masked, err := s.Mask(key)
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"value":"` + masked + `"}`
	r := s.Stream(true)
	var out strings.Builder
	for _, c := range raw {
		part, err := r.Write(string(c))
		if err != nil {
			t.Fatal(err)
		}
		out.WriteString(part)
	}
	tail, err := r.Finish()
	if err != nil {
		t.Fatal(err)
	}
	out.WriteString(tail)
	var got map[string]string
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got["value"] != key {
		t.Fatalf("wrong key: %q", got["value"])
	}
}

func TestMappingsAreRequestScoped(t *testing.T) {
	first, second := NewSession(), NewSession()
	const secret = "sk-abcdefghijklmnop"
	a, err := first.Mask(secret)
	if err != nil {
		t.Fatal(err)
	}
	b, err := second.Mask(secret)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("separate requests share a placeholder")
	}
	if _, err := second.Restore(a); err == nil {
		t.Fatal("cross-request token restored")
	}
}
