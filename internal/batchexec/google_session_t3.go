//go:build trvl_t3session

package batchexec

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TEST BUILD ONLY (MIK-11488 test T3; never in a release, never merged).
// Built only with -tags trvl_t3session. The results-page client keeps a
// session made only of the cookies Google itself sets on its answers, as an
// ordinary client does:
//   - it starts with no cookies and never sends GoogleConsentCookie (today's
//     client sends that constant; this one sends only what Google set);
//   - it keeps cookies only from google.com answers and sends them only to
//     google.com, for the Flights results page only;
//   - it never clears or changes them to get past a check: a refused session
//     is kept as it is, and trvl's pause stops every page until it ends;
//   - a consent page is recorded as such by the page log; nothing submits it.
//
// The session lives in a temporary folder (T3SessionDir) for the run's
// processes and holds nothing else; the T3 script removes it when the run
// ends.

// T3SessionDir is the session's folder.
var T3SessionDir = filepath.Join(os.TempDir(), "trvl-t3-session")

func init() {
	pageTransportHook = func(next http.RoundTripper) http.RoundTripper {
		if next == nil {
			next = http.DefaultTransport
		}
		return &t3Session{next: next, path: filepath.Join(T3SessionDir, "cookies.json")}
	}
}

type t3Cookie struct {
	Name, Value string
	Expires     time.Time // zero: a session cookie, kept for the run
}

type t3Session struct {
	next http.RoundTripper
	path string
	mu   sync.Mutex
}

func googleHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host == "google.com" || strings.HasSuffix(host, ".google.com")
}

func (s *t3Session) load(now time.Time) map[string]t3Cookie {
	jar := map[string]t3Cookie{}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return jar
	}
	var list []t3Cookie
	if json.Unmarshal(b, &list) != nil {
		return jar
	}
	for _, c := range list {
		if c.Expires.IsZero() || now.Before(c.Expires) {
			jar[c.Name] = c
		}
	}
	return jar
}

func (s *t3Session) save(jar map[string]t3Cookie) {
	list := make([]t3Cookie, 0, len(jar))
	for _, c := range jar {
		list = append(list, c)
	}
	b, err := json.Marshal(list)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(s.path), 0o700) == nil {
		_ = os.WriteFile(s.path, b, 0o600)
	}
}

func (s *t3Session) RoundTrip(req *http.Request) (*http.Response, error) {
	if !googleHost(req.URL.Hostname()) {
		return s.next.RoundTrip(req)
	}
	s.mu.Lock()
	jar := s.load(time.Now())
	s.mu.Unlock()
	out := req.Clone(req.Context())
	out.Header.Del("Cookie") // never the made-up consent constant
	for _, c := range jar {
		out.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
	}
	resp, err := s.next.RoundTrip(out)
	if err != nil || resp == nil {
		return resp, err
	}
	if set := resp.Cookies(); len(set) > 0 {
		now := time.Now()
		s.mu.Lock()
		jar = s.load(now)
		for _, c := range set {
			switch {
			case c.MaxAge < 0 || (!c.Expires.IsZero() && !now.Before(c.Expires)):
				delete(jar, c.Name) // Google removed it
			case c.MaxAge > 0:
				jar[c.Name] = t3Cookie{Name: c.Name, Value: c.Value, Expires: now.Add(time.Duration(c.MaxAge) * time.Second)}
			default:
				jar[c.Name] = t3Cookie{Name: c.Name, Value: c.Value, Expires: c.Expires}
			}
		}
		s.save(jar)
		s.mu.Unlock()
	}
	return resp, nil
}
