package master

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

const MinPassword = 10

// argon2id with the parameters OWASP recommends (19 MiB, 2 passes).
const (
	argonTime = 2
	argonMem  = 19 * 1024
)

func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	h := argon(pw, salt, 32)
	return base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(h)
}

func CheckPassword(stored, pw string) bool {
	s, h, ok := strings.Cut(stored, "$")
	salt, err1 := base64.RawStdEncoding.DecodeString(s)
	want, err2 := base64.RawStdEncoding.DecodeString(h)
	if !ok || err1 != nil || err2 != nil {
		return false
	}
	got := argon(pw, salt, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash keeps the login time the same for unknown names.
var dummyHash = HashPassword("dummy-password")

func newToken() (string, []byte) {
	b := make([]byte, 32)
	rand.Read(b)
	t := base64.RawURLEncoding.EncodeToString(b)
	return t, tokenHash(t)
}

func tokenHash(t string) []byte {
	h := sha256.Sum256([]byte(t))
	return h[:]
}

// --- TOTP (RFC 6238, SHA-1, 6 digits, 30 s) ---

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() string {
	b := make([]byte, 20)
	rand.Read(b)
	return b32.EncodeToString(b)
}

func totpCode(secret string, step int64) string {
	k, err := b32.DecodeString(secret)
	if err != nil {
		return ""
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, k)
	m.Write(msg[:])
	sum := m.Sum(nil)
	o := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[o:o+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}

// checkTOTP accepts the current step and one either side, but no step that was
// already used.
func checkTOTP(secret, code string, lastStep int64, now time.Time) (int64, bool) {
	code = strings.ReplaceAll(code, " ", "")
	cur := now.Unix() / 30
	for step := cur - 1; step <= cur+1; step++ {
		if step > lastStep && subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// limiter slows down password guessing.
type limiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
}

const limitWindow = 15 * time.Minute

func (l *limiter) recent(k string) []time.Time {
	var keep []time.Time
	for _, t := range l.fails[k] {
		if time.Since(t) < limitWindow {
			keep = append(keep, t)
		}
	}
	if keep == nil {
		delete(l.fails, k)
	} else {
		l.fails[k] = keep
	}
	return keep
}

// try counts an attempt and reports whether it is still allowed.
func (l *limiter) try(k string, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.recent(k)) >= max {
		return false
	}
	if l.fails == nil {
		l.fails = map[string][]time.Time{}
	}
	if len(l.fails) > 10000 {
		for old := range l.fails {
			l.recent(old) // forgets those that are over
		}
	}
	l.fails[k] = append(l.fails[k], time.Now())
	return true
}

// undo takes back the last attempt, which was a good one.
func (l *limiter) undo(k string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := len(l.fails[k]); n > 1 {
		l.fails[k] = l.fails[k][:n-1]
	} else {
		delete(l.fails, k)
	}
}

func (l *limiter) reset(k string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, k)
}

// source is the address that is slowed down. One customer has a whole /64 in IPv6.
func source(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Unmap().Is4() {
		return ip
	}
	p, _ := a.WithZone("").Prefix(64)
	return p.String()
}

// hashing limits the memory that many logins at once can use, 19 MB each.
var hashing = make(chan struct{}, 4)

func argon(pw string, salt []byte, size uint32) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(pw), salt, argonTime, argonMem, 1, size)
}
