package core

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
)

// A PIN keeps others who use this computer from switching the protection off.
// Whoever is an administrator can still remove the program.

const (
	pinOpen  = 10 * time.Minute // after a correct PIN
	pinWait  = time.Minute      // after too many wrong ones
	pinTries = 5
)

var errLocked = errors.New("اكتب الرقم السري")

func hashPIN(pin string, salt []byte) string {
	k, err := pbkdf2.Key(sha256.New, pin, salt, 200_000, 32)
	if err != nil {
		panic(err) // only for impossible key lengths
	}
	return hex.EncodeToString(salt) + ":" + hex.EncodeToString(k)
}

func validPIN(pin string) bool {
	return len(pin) >= 4 && len(pin) <= 8 && strings.Trim(pin, "0123456789") == ""
}

// unlock checks a PIN and unlocks the settings for a while.
func (a *App) unlock(pin string) error {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()
	want := a.config().PIN
	if want == "" {
		return nil
	}
	if a.pinFails >= pinTries {
		if time.Since(a.pinLast) < pinWait {
			return errors.New("محاولات كثيرة. انتظر دقيقة وجرّب من جديد")
		}
		a.pinFails = 0
	}
	salt, _ := hex.DecodeString(strings.SplitN(want, ":", 2)[0])
	if subtle.ConstantTimeCompare([]byte(hashPIN(pin, salt)), []byte(want)) != 1 {
		a.pinFails++
		a.pinLast = time.Now()
		return errors.New("الرقم السري غلط")
	}
	a.pinFails = 0
	a.mu.Lock()
	a.openUntil = time.Now().Add(pinOpen)
	a.mu.Unlock()
	return nil
}

func (a *App) isLocked() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.PIN != "" && !time.Now().Before(a.openUntil)
}

// owner wraps everything that weakens or changes the protection.
func (a *App) owner(f func(*http.Request) (any, error)) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		if a.isLocked() {
			return nil, errLocked
		}
		return f(r)
	}
}

func (a *App) apiUnlock(r *http.Request) (any, error) {
	var p struct{ PIN string }
	if err := body(r, &p); err != nil {
		return nil, err
	}
	if err := a.unlock(p.PIN); err != nil {
		return nil, err
	}
	return a.state(), nil
}

// apiPIN sets, changes or (when empty) removes the PIN.
func (a *App) apiPIN(r *http.Request) (any, error) {
	var p struct{ PIN string }
	if err := body(r, &p); err != nil {
		return nil, err
	}
	if p.PIN != "" && !validPIN(p.PIN) {
		return nil, errors.New("الرقم السري من 4 إلى 8 أرقام")
	}
	h := ""
	if p.PIN != "" {
		salt := make([]byte, 16)
		rand.Read(salt)
		h = hashPIN(p.PIN, salt)
	}
	if err := a.change(func(c *Config) error { c.PIN = h; return nil }); err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.openUntil = time.Time{}
	a.mu.Unlock()
	return a.state(), nil
}
