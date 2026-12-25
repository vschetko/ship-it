package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"time"
)

// The guest cookie (spec 0005 item 11, D27): a random session id, its issue time and a
// format version, signed with HMAC-SHA256. It names a session; it grants nothing else.
const (
	cookieName    = "shipit_guest"
	cookieVersion = 1
	cookieMaxAge  = 30 * 24 * time.Hour
	sessionIDLen  = 16                      // 128 bits
	cookieBodyLen = 1 + sessionIDLen + 8    // version, session id, issue time (Unix seconds)
	cookieLen     = cookieBodyLen + sha256.Size
)

type sessions struct {
	secret []byte
	now    func() time.Time
}

// verify returns the session id a cookie value names, or false for anything else: a bad
// encoding, length, version or signature, or a cookie issued over 30 days ago (or in the
// future).
func (s sessions) verify(value string) (string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) != cookieLen || raw[0] != cookieVersion {
		return "", false
	}
	body, sig := raw[:cookieBodyLen], raw[cookieBodyLen:]
	if !hmac.Equal(sig, s.sign(body)) {
		return "", false
	}
	issued := time.Unix(int64(binary.BigEndian.Uint64(body[1+sessionIDLen:])), 0) //nolint:gosec // signed by us
	age := s.now().Sub(issued)
	if age < -time.Minute || age >= cookieMaxAge {
		return "", false
	}
	return base64.RawURLEncoding.EncodeToString(body[1 : 1+sessionIDLen]), true
}

// issue makes a new session and its cookie value.
func (s sessions) issue() (session, value string, err error) {
	body := make([]byte, cookieBodyLen)
	body[0] = cookieVersion
	if _, err := rand.Read(body[1 : 1+sessionIDLen]); err != nil {
		return "", "", err
	}
	binary.BigEndian.PutUint64(body[1+sessionIDLen:], uint64(s.now().Unix())) //nolint:gosec // a time after 1970
	raw := append(body, s.sign(body)...)
	return base64.RawURLEncoding.EncodeToString(body[1 : 1+sessionIDLen]), base64.RawURLEncoding.EncodeToString(raw), nil
}

func (s sessions) sign(body []byte) []byte {
	m := hmac.New(sha256.New, s.secret)
	m.Write(body)
	return m.Sum(nil)
}

// fromRequest returns the session named by the request's cookie, if valid.
func (s sessions) fromRequest(r *http.Request) (string, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return "", false
	}
	return s.verify(c.Value)
}

type sessionKey struct{}

// middleware gives every request a session: the cookie's, or a new one, whose cookie the
// response sets before the handler writes anything.
func (s sessions) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, ok := s.fromRequest(r)
		if !ok {
			var value string
			var err error
			session, value, err = s.issue()
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "", "")
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name: cookieName, Value: value, Path: "/", MaxAge: int(cookieMaxAge / time.Second),
				HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
			})
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, session)))
	})
}

func sessionFrom(ctx context.Context) string {
	s, _ := ctx.Value(sessionKey{}).(string)
	return s
}
