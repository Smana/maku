// SPDX-License-Identifier: Apache-2.0

// Package auth signs people in.
package auth

import (
	"errors"
	"time"
)

// ErrInvalidCredentials is returned when the user name or password does not match.
var ErrInvalidCredentials = errors.New("invalid credentials")

// Session is one signed-in person.
type Session struct {
	User string
	end  time.Time
}

// Login opens a session that lasts d.
func Login(user string, d time.Duration) Session { return Session{User: user, end: time.Now().Add(d)} }

// Authenticate checks user and password against store and opens a session that lasts d.
func Authenticate(store map[string]string, user, password string, d time.Duration) (Session, error) {
	if want, ok := store[user]; !ok || want != password {
		return Session{}, ErrInvalidCredentials
	}
	return Login(user, d), nil
}

// Valid is whether the session is still open.
func (s Session) Valid() bool { return time.Now().Before(s.end) }
