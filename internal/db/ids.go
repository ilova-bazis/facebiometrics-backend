package db

import (
	"crypto/rand"
	"encoding/base32"
	"strings"
)

// GenerateID creates a short, URL-safe prefixed identifier.
func GenerateID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	enc := base32.HexEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	return prefix + strings.ToLower(enc)
}

const (
	PrefixUser      = "user_"
	PrefixSource    = "src_"
	PrefixFace      = "face_"
	PrefixEmbedding = "vec_"
	PrefixPerson    = "person_"
	PrefixDecision  = "decision_"
	PrefixReference = "ref_"
	PrefixJob       = "job_"
)
