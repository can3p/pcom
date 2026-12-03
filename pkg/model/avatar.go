package model

import (
	"hash/fnv"
	"strings"
	"unicode/utf8"
)

// AvatarHues is how many colours the lettered circle of a user without a
// picture can take: the --avatar-hue-N token pairs of _tokens.scss.
const AvatarHues = 6

// AvatarInitial is the letter shown in place of a missing picture: the first
// letter of the username, upper case.
func (m *User) AvatarInitial() string {
	if m == nil {
		return "?"
	}

	r, _ := utf8.DecodeRuneInString(m.Username)
	if r == utf8.RuneError {
		return "?"
	}

	return strings.ToUpper(string(r))
}

// AvatarHue is the colour of the lettered circle, 1 to AvatarHues, the same
// for a username every time.
func (m *User) AvatarHue() int {
	var username string
	if m != nil {
		username = m.Username
	}

	h := fnv.New32a()
	_, _ = h.Write([]byte(username))

	return int(h.Sum32()%AvatarHues) + 1
}
