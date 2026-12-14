// Package checker supplies the pinned C++17 checker environment.
package checker

import (
	"crypto/sha256"
	_ "embed"
)

//go:embed assets/text.cpp
var Default string

//go:embed assets/testlib.h
var Header string

func Digest(code string) []byte {
	h := sha256.Sum256([]byte(code))
	return h[:]
}
