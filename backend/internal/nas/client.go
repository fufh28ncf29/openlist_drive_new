package nas

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
)

type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}
type dsmCap struct {
	Path          string `json:"path"`
	MinVersion    int    `json:"minVersion"`
	MaxVersion    int    `json:"maxVersion"`
	RequestFormat string `json:"requestFormat"`
}

type Session struct {
	config      string
	route       Route
	proof       string
	base        string
	insecure    bool
	username    string
	client      *http.Client
	token       string
	synoToken   string
	caps        map[string]dsmCap
	Kind, Owner string
	OpenList    openlist.Client
}

func (m *Manager) Forget(id string) { m.mu.Lock(); defer m.mu.Unlock(); delete(m.sessions, id) }
func (m *Manager) get(s Service) *Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if a := m.sessions[s.ID]; a != nil && a.config == fingerprint(s) {
		return a
	}
	return nil
}
func (m *Manager) Route(s Service) Route {
	if a := m.get(s); a != nil {
		r := a.route
		r.Authenticated = a.route.Online && a.Owner != ""
		r.Username = a.username
		return r
	}
	return Route{Service: s.ID}
}
func (m *Manager) Use(s Service) (*Session, error) {
	a := m.get(s)
	if a == nil || !a.route.Online || a.Owner == "" {
		return nil, openlist.ErrAuth
	}
	return a, nil
}
func (m *Manager) set(a *Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessions == nil {
		m.sessions = map[string]*Session{}
	}
	m.sessions[a.route.Service] = a
}
func (a *Session) request(ctx context.Context, p string, form url.Values) ([]byte, *http.Response, error) {
	method := "GET"
	var body io.Reader
	if form != nil {
		method = "POST"
		body = strings.NewReader(form.Encode())
	}
	r, err := http.NewRequestWithContext(ctx, method, a.base+p, body)
	if err != nil {
		return nil, nil, os.ErrInvalid
	}
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if a.Kind == "tailscale" && a.token != "" {
		r.Header.Set("Authorization", "Bearer "+a.token)
	}
	if a.Kind == "dsm" {
		if a.token != "" {
			r.Header.Set("Cookie", "id="+a.token)
		}
		if a.synoToken != "" {
			r.Header.Set("X-SYNO-TOKEN", a.synoToken)
		}
	}
	if a.Kind == "qbittorrent" {
		r.Header.Set("Referer", a.base+"/")
	}
	res, err := a.client.Do(r)
	if err != nil {
		return nil, nil, openlist.ErrUpstream
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if err != nil || len(data) > 8<<20 {
		return nil, res, openlist.ErrUpstream
	}
	switch res.StatusCode {
	case 401, 403:
		return nil, res, openlist.ErrAuth
	case 404:
		return nil, res, openlist.ErrNotFound
	}
	if res.StatusCode/100 != 2 {
		return nil, res, openlist.ErrUpstream
	}
	return data, res, nil
}
func fresh(kind, base string, insecureTLS bool) *Session {
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{DisableKeepAlives: true}
	if insecureTLS {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &Session{
		Kind:     kind,
		base:     base,
		insecure: insecureTLS,
		client: &http.Client{
			Transport:     tr,
			Jar:           jar,
			Timeout:       12 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Probe without credentials. Once a session has connected to a primary endpoint,
// failing over to a backup endpoint requires proving the pinned identity; during
// initial discovery (no prior connected endpoint), endpoints are tried in priority order.
func (a *Session) probe(ctx context.Context) (string, bool) {
	p := map[string]string{"openlist": "/api/public/settings", "dsm": "/webapi/query.cgi?api=SYNO.API.Info&version=1&method=query&query=SYNO.API.Auth", "qbittorrent": "/api/v2/app/version", "tailscale": "/localapi/v0/status"}[a.Kind]
	data, res, err := a.request(ctx, p, nil)
	if err != nil && err != openlist.ErrAuth {
		return "", false
	}
	var v struct {
		Code    int
		Success bool
		Self    struct{ ID string }
	}
	if err == nil {
		if a.Kind == "qbittorrent" {
			if !strings.HasPrefix(strings.TrimSpace(string(data)), "v") {
				return "", false
			}
		} else if json.Unmarshal(data, &v) != nil || a.Kind == "dsm" && !v.Success || a.Kind == "openlist" && v.Code != 200 || a.Kind == "tailscale" && v.Self.ID == "" {
			return "", false
		}
	}
	if a.Kind == "tailscale" && v.Self.ID != "" {
		return "node:" + v.Self.ID, true
	}
	// A shared reverse proxy certificate alone cannot identify a service.
	if res.TLS != nil && len(res.TLS.VerifiedChains) > 0 && res.Header.Get("X-Drive-Service-ID") != "" {
		cert := res.TLS.PeerCertificates[0]
		return fmt.Sprintf("%x:%s:%s", sha256.Sum256(cert.RawSubjectPublicKeyInfo), res.Request.URL.Path, res.Header.Get("X-Drive-Service-ID")), true
	}
	return "", true
}
func (m *Manager) Probe(ctx context.Context, s Service) Route {
	prev := m.get(s)
	a := &Session{config: fingerprint(s), Kind: s.Kind, route: Route{Service: s.ID}}
	if prev != nil {
		a.proof = prev.proof
	}
	eps := slices.Clone(s.Endpoints)
	slices.SortStableFunc(eps, func(x, y Endpoint) int {
		if x.Priority < y.Priority {
			return -1
		}
		if x.Priority > y.Priority {
			return 1
		}
		return 0
	})
	hadSession := prev != nil && prev.base != ""
	for i, e := range eps {
		if i != 0 && hadSession && a.proof == "" {
			break
		}
		base := strings.TrimRight(e.URL, "/")
		insecure := allowInsecureTLS(e, s.InsecureTLS)
		start := time.Now()
		timeout, cancel := context.WithTimeout(ctx, 4*time.Second)
		proof, ok := fresh(s.Kind, base, insecure).probe(timeout)
		cancel()
		if !ok || a.proof != "" && proof != a.proof {
			continue
		}
		if prev != nil && prev.base == base {
			*a = *prev
		}
		a.base = base
		a.insecure = insecure
		a.proof = proof
		a.route = Route{
			Service:       s.ID,
			Endpoint:      &e.ID,
			Online:        true,
			Latency:       time.Since(start).Milliseconds(),
			Authenticated: a.Owner != "",
			Username:      a.username,
		}
		break
	}
	if !a.route.Online {
		retry := time.Now().UTC().Add(time.Minute)
		a.route.Retry = &retry
	}
	m.set(a)
	return a.route
}

type Auth struct {
	State string `json:"state"`
}

func (m *Manager) Login(ctx context.Context, s Service, in openlist.Login) (Auth, error) {
	if (in.Token == "") == (in.Username == "") || in.Token != "" && (in.Password != "" || in.OTP != "") || in.Username != "" && in.Password == "" {
		return Auth{}, os.ErrInvalid
	}
	prev := m.get(s)
	if prev == nil || !prev.route.Online {
		m.Probe(ctx, s)
		prev = m.get(s)
	}
	if prev == nil || !prev.route.Online {
		return Auth{}, openlist.ErrUpstream
	}
	a := fresh(s.Kind, prev.base, prev.insecure)
	a.route = prev.route
	a.proof = prev.proof
	a.config = prev.config
	user := in.Username
	switch s.Kind {
	case "openlist":
		c, account, err := (openlist.Client{Base: a.base}).Authenticate(ctx, in)
		if err != nil {
			return Auth{}, err
		}
		a.OpenList = c
		user = account.ID
	case "qbittorrent":
		if in.Token != "" || in.OTP != "" {
			return Auth{}, os.ErrInvalid
		}
		data, _, err := a.request(ctx, "/api/v2/auth/login", url.Values{"username": {in.Username}, "password": {in.Password}})
		if err != nil {
			return Auth{}, err
		}
		if strings.TrimSpace(string(data)) != "Ok." {
			return Auth{}, openlist.ErrAuth
		}
		if _, _, err = a.request(ctx, "/api/v2/app/version", nil); err != nil {
			return Auth{}, err
		}
	case "dsm":
		if in.Token != "" {
			return Auth{}, os.ErrInvalid
		}
		a.discoverCapabilities(ctx)
		authVersion := 6
		if cap, ok := a.caps["SYNO.API.Auth"]; ok && cap.MaxVersion >= 7 {
			authVersion = 7
		}
		form := url.Values{
			"account":           {in.Username},
			"passwd":            {in.Password},
			"otp_code":          {in.OTP},
			"format":            {"sid"},
			"session":           {"OpenListDrive"},
			"enable_syno_token": {"yes"},
		}
		var out struct {
			SID       string `json:"sid"`
			SynoToken string `json:"synotoken"`
		}
		err := a.dsmCall(ctx, "SYNO.API.Auth", "login", authVersion, form, &out)
		if err == otpRequired {
			return Auth{"otpRequired"}, nil
		}
		if err != nil {
			return Auth{}, err
		}
		if out.SID == "" {
			return Auth{}, openlist.ErrAuth
		}
		a.token = out.SID
		a.synoToken = out.SynoToken
	case "tailscale":
		if in.Token == "" {
			return Auth{}, os.ErrInvalid
		}
		a.token = in.Token
		if _, err := a.Peers(ctx); err != nil {
			return Auth{}, err
		}
		user = fingerprint(in.Token)
	default:
		return Auth{}, os.ErrInvalid
	}
	a.Owner = fingerprint([]string{s.ID, a.config, user})
	a.username = in.Username
	a.route.Authenticated = true
	a.route.Username = in.Username
	m.set(a)
	return Auth{"authenticated"}, nil
}
func (m *Manager) Logout(ctx context.Context, s Service) error {
	a := m.get(s)
	m.Forget(s.ID)
	if a == nil || a.Owner == "" {
		return nil
	}
	var err error
	switch s.Kind {
	case "qbittorrent":
		_, _, err = a.request(ctx, "/api/v2/auth/logout", url.Values{})
	case "dsm":
		err = a.dsm(ctx, "SYNO.API.Auth", "logout", url.Values{"session": {"OpenListDrive"}}, nil)
	}
	if err == openlist.ErrAuth {
		return nil
	}
	return err
}
