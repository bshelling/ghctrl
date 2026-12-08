// Package github wraps the GitHub REST and GraphQL APIs for ghctrl.
//
// Auth comes from the gh CLI (env GH_TOKEN/GITHUB_TOKEN, gh's config, or
// `gh auth token` for keyring-stored tokens) via go-gh.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"
)

// Client talks to one GitHub host as one user.
type Client struct {
	host  string
	rest  *api.RESTClient
	gql   *api.GraphQLClient
	trans *etagTransport

	loginOnce sync.Once
	login     string
	loginErr  error

	teamsMu sync.Mutex
	teams   map[string]map[string]bool // org (lowercase) -> team slugs

	progressMu sync.Mutex
	progress   map[string]int // "runID:attempt" -> percent, completed runs only
}

// New builds a client for host ("" = gh default host).
func New(host string) (*Client, error) {
	if host == "" {
		host, _ = auth.DefaultHost()
	}
	token, _ := auth.TokenForHost(host)
	if token == "" {
		return nil, fmt.Errorf("no GitHub token for %s: run `gh auth login --hostname %s`", host, host)
	}
	return NewWithOptions(api.ClientOptions{Host: host, AuthToken: token})
}

// NewWithOptions builds a client from explicit go-gh options (tests point
// Transport at an httptest server).
func NewWithOptions(opts api.ClientOptions) (*Client, error) {
	base := opts.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	t := &etagTransport{base: base, cache: map[string]cachedResp{}}
	t.remaining.Store(-1)
	opts.Transport = t
	if opts.Timeout == 0 {
		opts.Timeout = 30 * time.Second
	}
	if opts.Headers == nil {
		opts.Headers = map[string]string{}
	}
	opts.Headers["X-GitHub-Api-Version"] = "2022-11-28"
	rest, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, err
	}
	gql, err := api.NewGraphQLClient(opts)
	if err != nil {
		return nil, err
	}
	return &Client{host: opts.Host, rest: rest, gql: gql, trans: t}, nil
}

// Host returns the configured host.
func (c *Client) Host() string { return c.host }

// RateRemaining returns the last seen X-RateLimit-Remaining, or -1.
func (c *Client) RateRemaining() int64 { return c.trans.remaining.Load() }

// Login returns the authenticated user's login (cached).
func (c *Client) Login(ctx context.Context) (string, error) {
	c.loginOnce.Do(func() {
		var resp struct {
			Viewer struct{ Login string }
		}
		c.loginErr = c.gql.DoWithContext(ctx, `query{viewer{login}}`, nil, &resp)
		c.login = resp.Viewer.Login
	})
	return c.login, c.loginErr
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.rest.DoWithContext(ctx, http.MethodGet, path, nil, out)
}

func (c *Client) send(ctx context.Context, method, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	return c.rest.DoWithContext(ctx, method, path, r, out)
}

func (c *Client) graphql(ctx context.Context, query string, vars map[string]any, out any) error {
	return c.gql.DoWithContext(ctx, query, vars, out)
}

// IsNotFound reports whether err is an HTTP 404 (or 403 on resources the
// token can't see, which GitHub uses for e.g. Actions-disabled repos).
func IsNotFound(err error) bool {
	var he *api.HTTPError
	return errors.As(err, &he) && (he.StatusCode == http.StatusNotFound || he.StatusCode == http.StatusForbidden && !strings.Contains(strings.ToLower(he.Message), "rate limit"))
}

// IsRateLimited reports whether err is a primary or secondary rate limit.
func IsRateLimited(err error) bool {
	var he *api.HTTPError
	if !errors.As(err, &he) {
		return false
	}
	return he.StatusCode == http.StatusTooManyRequests ||
		(he.StatusCode == http.StatusForbidden && strings.Contains(strings.ToLower(he.Message), "rate limit"))
}

// etagTransport replays cached bodies on 304 Not Modified so callers always
// see a 200. Conditional requests that return 304 don't count against the
// REST rate limit, which keeps four polling panes cheap.
type etagTransport struct {
	base      http.RoundTripper
	mu        sync.Mutex
	cache     map[string]cachedResp
	remaining atomic.Int64
}

type cachedResp struct {
	etag   string
	body   []byte
	header http.Header
}

func (t *etagTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	key := req.URL.String()
	cacheable := req.Method == http.MethodGet
	if cacheable {
		t.mu.Lock()
		c, ok := t.cache[key]
		t.mu.Unlock()
		if ok {
			req = req.Clone(req.Context())
			req.Header.Set("If-None-Match", c.etag)
		}
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if v := resp.Header.Get("X-RateLimit-Remaining"); v != "" {
		var n int64
		if _, err := fmt.Sscan(v, &n); err == nil {
			t.remaining.Store(n)
		}
	}
	if !cacheable {
		return resp, nil
	}
	switch {
	case resp.StatusCode == http.StatusNotModified:
		t.mu.Lock()
		c, ok := t.cache[key]
		t.mu.Unlock()
		if !ok {
			return resp, nil
		}
		resp.Body.Close()
		h := c.header.Clone()
		for k, v := range resp.Header { // fresher rate-limit/poll headers
			h[k] = v
		}
		return &http.Response{
			Status: "200 OK", StatusCode: http.StatusOK,
			Proto: resp.Proto, ProtoMajor: resp.ProtoMajor, ProtoMinor: resp.ProtoMinor,
			Header: h, Body: io.NopCloser(bytes.NewReader(c.body)),
			ContentLength: int64(len(c.body)), Request: req,
		}, nil
	case resp.StatusCode == http.StatusOK && resp.Header.Get("ETag") != "":
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		t.mu.Lock()
		t.cache[key] = cachedResp{etag: resp.Header.Get("ETag"), body: body, header: resp.Header.Clone()}
		t.mu.Unlock()
		resp.Body = io.NopCloser(bytes.NewReader(body))
	}
	return resp, nil
}

// splitRepo splits "owner/name".
func splitRepo(full string) (owner, name string, ok bool) {
	owner, name, ok = strings.Cut(full, "/")
	return owner, name, ok && owner != "" && name != "" && !strings.Contains(name, "/")
}
