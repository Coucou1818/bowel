// Package mihomo is a small client of mihomo's external controller (the
// RESTful API that Clash dashboards use).
package mihomo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to one mihomo instance, over a unix socket or TCP.
type Client struct {
	base   string
	secret string
	http   *http.Client
	stream *http.Client // without a timeout, for streaming endpoints
}

// NewUnix returns a client of a controller listening on a unix socket
// (external-controller-unix), which needs no secret.
func NewUnix(socket string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}
	return newClient("http://mihomo", "", &http.Transport{DialContext: dial, DisableCompression: true})
}

// NewTCP returns a client of a controller on addr, e.g. "127.0.0.1:9097".
func NewTCP(addr, secret string) *Client {
	return newClient("http://"+addr, secret, &http.Transport{Proxy: nil, DisableCompression: true})
}

func newClient(base, secret string, t *http.Transport) *Client {
	return &Client{
		base:   base,
		secret: secret,
		http:   &http.Client{Transport: t, Timeout: 15 * time.Second},
		stream: &http.Client{Transport: t},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		b, _ := io.ReadAll(resp.Body)
		if json.Unmarshal(b, &e) == nil && e.Message != "" {
			return &apiError{e.Message}
		}
		return fmt.Errorf("mihomo: %s %s: %s", method, path, resp.Status)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// apiError is what the core said of a request it refused or failed; any
// other error of do means there was no answer from the core itself.
type apiError struct{ msg string }

func (e *apiError) Error() string { return "mihomo: " + e.msg }

// Version is the answer of GET /version.
type Version struct {
	Meta    bool   `json:"meta"`
	Version string `json:"version"`
}

func (c *Client) Version(ctx context.Context) (Version, error) {
	var v Version
	err := c.do(ctx, http.MethodGet, "/version", nil, &v)
	return v, err
}

// Config is the part of GET /configs the client uses.
type Config struct {
	Mode      string `json:"mode"`
	MixedPort int    `json:"mixed-port"`
	AllowLan  bool   `json:"allow-lan"`
	LogLevel  string `json:"log-level"`
	IPv6      bool   `json:"ipv6"`
	// Tun is the TUN listener as it is, not as the config asked for it:
	// a device the core could not bring up reads as not enabled.
	Tun struct {
		Enable bool   `json:"enable"`
		Device string `json:"device"`
	} `json:"tun"`
}

func (c *Client) Config(ctx context.Context) (Config, error) {
	var v Config
	err := c.do(ctx, http.MethodGet, "/configs", nil, &v)
	return v, err
}

// Patch changes settings of the running config, e.g. {"mode": "global"}.
func (c *Client) Patch(ctx context.Context, fields map[string]any) error {
	return c.do(ctx, http.MethodPatch, "/configs", fields, nil)
}

// Reload makes mihomo load the config file at path again.
func (c *Client) Reload(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodPut, "/configs?force=true", map[string]string{"path": path}, nil)
}

// SmartPlaceholder is the literal value vernesong/mihomo returns in `now` for
// a Smart group when the user has not pinned a specific node.
const SmartPlaceholder = "Smart - Select"

// Proxy is one entry of GET /proxies: a node or a group.
type Proxy struct {
	Name    string    `json:"name"`
	Type    string    `json:"type"`
	Now     string    `json:"now,omitempty"`
	All     []string  `json:"all,omitempty"`
	UDP     bool      `json:"udp"`
	Alive   bool      `json:"alive"`
	Hidden  bool      `json:"hidden,omitempty"`
	Icon    string    `json:"icon,omitempty"`
	History []History `json:"history"`
	// Extra holds the tests of each URL apart; History has every test.
	Extra map[string]URLTests `json:"extra,omitempty"`

	// Smart-group fields returned by vernesong/mihomo.
	Fixed       string `json:"fixed,omitempty"`
	UseLightGBM bool   `json:"useLightGBM,omitempty"`
	CollectData bool   `json:"collectData,omitempty"`
	PreferASN   bool   `json:"preferASN,omitempty"`

	// DialerProxy is the proxy or group a node reaches its server through,
	// "" when it dials by itself.
	DialerProxy string `json:"dialer-proxy,omitempty"`
}

// IsSmart reports whether p is a Smart policy group from vernesong/mihomo.
func (p Proxy) IsSmart() bool { return strings.EqualFold(p.Type, "smart") }

// SmartAuto reports whether p is a Smart group selecting nodes automatically
// rather than pinned to a specific member.
func (p Proxy) SmartAuto() bool {
	return p.IsSmart() && p.Fixed == "" && (p.Now == "" || p.Now == SmartPlaceholder)
}

type History struct {
	Time  time.Time `json:"time"`
	Delay int       `json:"delay"`
}

// URLTests are a proxy's tests of one URL.
type URLTests struct {
	Alive   bool      `json:"alive"`
	History []History `json:"history"`
}

// HistoryOf is the proxy's tests of url; none if it wasn't tested with it.
func (p Proxy) HistoryOf(url string) []History {
	return p.Extra[url].History
}

// Private says whether p leads into a private network rather than out to
// the internet: a Tailscale node reaches the devices of a tailnet, and
// anything else only through an exit node, if the tailnet has one.
func (p Proxy) Private() bool { return p.Type == "Tailscale" }

// ResultsOf are p's tests of url that tell whether p works, which is what
// a node's delay, its timeouts and a group's being down are read from. A
// site that doesn't answer through a private node says nothing of the
// node: only its successes count, and until one it reads as not tested.
// When p was last tested is still HistoryOf's.
func (p Proxy) ResultsOf(url string) []History { return p.results(p.HistoryOf(url)) }

// Results are History, read as ResultsOf reads the tests of one URL.
func (p Proxy) Results() []History { return p.results(p.History) }

func (p Proxy) results(tests []History) []History {
	if !p.Private() {
		return tests
	}
	var out []History
	for _, h := range tests {
		if h.Delay > 0 {
			out = append(out, h)
		}
	}
	return out
}

// Proxies is GET /proxies: the groups and the built-in proxies. The nodes
// of proxy-providers are only in ProxyProviders.
func (c *Client) Proxies(ctx context.Context) (map[string]Proxy, error) {
	var v struct {
		Proxies map[string]Proxy `json:"proxies"`
	}
	err := c.do(ctx, http.MethodGet, "/proxies", nil, &v)
	return v.Proxies, err
}

// Proxy is GET /proxies/<name>: that group or proxy alone.
func (c *Client) Proxy(ctx context.Context, name string) (Proxy, error) {
	var v Proxy
	err := c.do(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name), nil, &v)
	return v, err
}

// Select makes the selector group use the proxy name.
func (c *Client) Select(ctx context.Context, group, name string) error {
	return c.do(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group), map[string]string{"name": name}, nil)
}

// NodeDelay requests testURL through a node of a provider and returns how
// long that took in milliseconds. /proxies/<name>/delay doesn't know
// provider nodes. expected is the statuses that count as an answer
// (routes.Expected), "" for any. The delay returned is the answer's
// whatever its status: one not expected is a failure only in the node's
// tests of this URL, which is where results are read from.
func (c *Client) NodeDelay(ctx context.Context, provider, name, testURL, expected string, timeout time.Duration) (int, error) {
	var v struct {
		Delay int `json:"delay"`
	}
	err := c.do(ctx, http.MethodGet, "/providers/proxies/"+url.PathEscape(provider)+"/"+url.PathEscape(name)+"/healthcheck?"+delayQuery(testURL, expected, timeout), nil, &v)
	return v.Delay, err
}

// ProxyDelay tests one top-level proxy as NodeDelay tests a provider's
// node, which also starts one that starts on first use.
func (c *Client) ProxyDelay(ctx context.Context, name, testURL, expected string, timeout time.Duration) (int, error) {
	var v struct {
		Delay int `json:"delay"`
	}
	err := c.do(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name)+"/delay?"+delayQuery(testURL, expected, timeout), nil, &v)
	return v.Delay, err
}

func delayQuery(testURL, expected string, timeout time.Duration) string {
	q := url.Values{"url": {testURL}, "timeout": {fmt.Sprint(timeout.Milliseconds())}}
	if expected != "" {
		q.Set("expected", expected)
	}
	return q.Encode()
}

// GroupDelay tests every proxy of a group; proxies that failed are absent.
func (c *Client) GroupDelay(ctx context.Context, group, testURL string, timeout time.Duration) (map[string]int, error) {
	q := url.Values{"url": {testURL}, "timeout": {fmt.Sprint(timeout.Milliseconds())}}
	v := map[string]int{}
	err := c.do(ctx, http.MethodGet, "/group/"+url.PathEscape(group)+"/delay?"+q.Encode(), nil, &v)
	return v, err
}

// Snapshot is the answer of GET /connections.
type Snapshot struct {
	DownloadTotal int64        `json:"downloadTotal"`
	UploadTotal   int64        `json:"uploadTotal"`
	Memory        int64        `json:"memory"`
	Connections   []Connection `json:"connections"`
}

type Connection struct {
	ID          string    `json:"id"`
	Upload      int64     `json:"upload"`
	Download    int64     `json:"download"`
	Start       time.Time `json:"start"`
	Chains      []string  `json:"chains"`
	Rule        string    `json:"rule"`
	RulePayload string    `json:"rulePayload"`
	Metadata    struct {
		Network         string `json:"network"`
		Type            string `json:"type"`
		Host            string `json:"host"`
		SniffHost       string `json:"sniffHost"`
		SourceIP        string `json:"sourceIP"`
		SourcePort      string `json:"sourcePort"`
		DestinationIP   string `json:"destinationIP"`
		DestinationPort string `json:"destinationPort"`
		Process         string `json:"process"`
		ProcessPath     string `json:"processPath"`
		InboundName     string `json:"inboundName"`
	} `json:"metadata"`
}

func (c *Client) Connections(ctx context.Context) (Snapshot, error) {
	var v Snapshot
	err := c.do(ctx, http.MethodGet, "/connections", nil, &v)
	return v, err
}

func (c *Client) CloseConnection(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, nil)
}

func (c *Client) CloseAllConnections(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/connections", nil, nil)
}

// Traffic is one sample of GET /traffic: bytes per second.
type Traffic struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

// StreamTraffic calls fn with a sample every second until ctx ends or the
// stream breaks.
func (c *Client) StreamTraffic(ctx context.Context, fn func(Traffic)) error {
	return streamJSON(ctx, c, "/traffic", fn)
}

// Log is one line of GET /logs.
type Log struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
}

func (c *Client) StreamLogs(ctx context.Context, level string, fn func(Log)) error {
	return streamJSON(ctx, c, "/logs?level="+url.QueryEscape(level), fn)
}

func streamJSON[T any](ctx context.Context, c *Client, path string, fn func(T)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	resp, err := c.stream.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("mihomo: GET %s: %s", path, resp.Status)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var v T
		if json.Unmarshal([]byte(line), &v) == nil {
			fn(v)
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return ctx.Err()
}

// ProxyProvider is one entry of GET /providers/proxies.
type ProxyProvider struct {
	Name        string    `json:"name"`
	Type        string    `json:"type"`
	VehicleType string    `json:"vehicleType"`
	Proxies     []Proxy   `json:"proxies"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (c *Client) ProxyProviders(ctx context.Context) (map[string]ProxyProvider, error) {
	var v struct {
		Providers map[string]ProxyProvider `json:"providers"`
	}
	err := c.do(ctx, http.MethodGet, "/providers/proxies", nil, &v)
	return v.Providers, err
}

// ProxyProvider is GET /providers/proxies/<name>: that provider alone.
func (c *Client) ProxyProvider(ctx context.Context, name string) (ProxyProvider, error) {
	var v ProxyProvider
	err := c.do(ctx, http.MethodGet, "/providers/proxies/"+url.PathEscape(name), nil, &v)
	return v, err
}

// RuleProvider is one entry of GET /providers/rules. One the core has not
// been able to download yet has no rules.
type RuleProvider struct {
	Name      string    `json:"name"`
	Behavior  string    `json:"behavior"`
	RuleCount int       `json:"ruleCount"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (c *Client) RuleProviders(ctx context.Context) (map[string]RuleProvider, error) {
	var v struct {
		Providers map[string]RuleProvider `json:"providers"`
	}
	err := c.do(ctx, http.MethodGet, "/providers/rules", nil, &v)
	return v.Providers, err
}

// HealthCheck tests every node of a provider.
func (c *Client) HealthCheck(ctx context.Context, provider string) error {
	return c.do(ctx, http.MethodGet, "/providers/proxies/"+url.PathEscape(provider)+"/healthcheck", nil, nil)
}

// ReloadRuleSet makes the core read a rule-provider again.
func (c *Client) ReloadRuleSet(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPut, "/providers/rules/"+url.PathEscape(name), nil, nil)
}

// UpdateGeo makes the core download the geo databases again, from the
// config's geox-url. It answers before the download ends.
func (c *Client) UpdateGeo(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/configs/geo", map[string]any{}, nil)
}

// LookupIP resolves host with the core's resolver, which answers real
// addresses even when the system's DNS is hijacked by TUN. It fails when
// the config has no dns section.
func (c *Client) LookupIP(ctx context.Context, host string) (string, error) {
	var v struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	q := url.Values{"name": {host}, "type": {"A"}}
	if err := c.do(ctx, http.MethodGet, "/dns/query?"+q.Encode(), nil, &v); err != nil {
		return "", err
	}
	for _, a := range v.Answer {
		if a.Type == 1 { // A, not a CNAME on the way there
			return a.Data, nil
		}
	}
	return "", fmt.Errorf("mihomo: no address for %s", host)
}

// NameResult is what a lookup by the core's resolver came to.
type NameResult int

const (
	NameUnknown  NameResult = iota // the core could not be asked
	NameFound                      // the name has an address the core uses
	NameMissing                    // a server answered, with no such address
	NameNoAnswer                   // no server answered, or only with a failure
)

// ResolveName looks host up as the core does for a connection: both address
// families while the core has IPv6 on, IPv4 alone otherwise. A lookup that
// outlasts ctx's deadline had no answer. It asks the core's main resolver,
// the only one /dns/query reaches: that is the one for the nodes' own names
// only while the config gives them no proxy-server-nameserver. The core's
// hosts, which come before any server, are not looked at.
func (c *Client) ResolveName(ctx context.Context, host string) NameResult {
	cfg, err := c.Config(ctx)
	if err != nil {
		return NameUnknown
	}
	if !cfg.IPv6 {
		return c.resolveType(ctx, host, "A", 1)
	}
	v6 := make(chan NameResult, 1)
	go func() { v6 <- c.resolveType(ctx, host, "AAAA", 28) }()
	v4 := c.resolveType(ctx, host, "A", 1)
	if v4 == NameFound {
		return v4
	}
	six := <-v6
	switch {
	case six == NameFound:
		return six
	case v4 == NameUnknown || six == NameUnknown:
		return NameUnknown
	case v4 == NameNoAnswer || six == NameNoAnswer:
		return NameNoAnswer
	}
	return NameMissing
}

func (c *Client) resolveType(ctx context.Context, host, name string, number int) NameResult {
	var v struct {
		Answer []struct {
			Type int `json:"type"`
		} `json:"Answer"`
	}
	q := url.Values{"name": {host}, "type": {name}}
	err := c.do(ctx, http.MethodGet, "/dns/query?"+q.Encode(), nil, &v)
	var said *apiError
	switch {
	case errors.As(err, &said):
		if said.msg == "DNS section is disabled" {
			return NameUnknown
		}
		return NameNoAnswer
	case errors.Is(err, context.DeadlineExceeded):
		return NameNoAnswer
	case err != nil:
		return NameUnknown
	}
	for _, a := range v.Answer {
		if a.Type == number { // not a CNAME on the way there
			return NameFound
		}
	}
	return NameMissing
}

// FlushFakeIP forgets the fake-ip mappings.
func (c *Client) FlushFakeIP(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/cache/fakeip/flush", nil, nil)
}

// FlushDNS empties the resolver's cache.
func (c *Client) FlushDNS(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/cache/dns/flush", nil, nil)
}
