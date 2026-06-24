package db

import (
	"strings"
	"testing"
)

func TestGenerateID(t *testing.T) {
	prefix := "test_"
	id := GenerateID(prefix)

	if !strings.HasPrefix(id, prefix) {
		t.Fatalf("expected prefix %q, got %q", prefix, id)
	}

	// Should be unique across many generations.
	seen := map[string]bool{id: true}
	for i := 0; i < 1000; i++ {
		next := GenerateID(prefix)
		if seen[next] {
			t.Fatalf("duplicate id generated: %s", next)
		}
		seen[next] = true
	}
}

func TestGenerateIDPrefixes(t *testing.T) {
	cases := map[string]string{
		"user":      PrefixUser,
		"source":    PrefixSource,
		"face":      PrefixFace,
		"embedding": PrefixEmbedding,
		"person":    PrefixPerson,
		"decision":  PrefixDecision,
		"reference": PrefixReference,
	}

	for name, prefix := range cases {
		t.Run(name, func(t *testing.T) {
			id := GenerateID(prefix)
			if !strings.HasPrefix(id, prefix) {
				t.Fatalf("expected prefix %q, got %q", prefix, id)
			}
		})
	}
}
