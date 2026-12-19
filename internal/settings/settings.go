// Package settings keeps the app's preferences in a JSON file.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

type Settings struct {
	// Language is the interface's: zh, zh-Hant, en or ja (i18n.Languages).
	Language string `json:"language"`
	// Accent is the interface's theme color: "#RRGGBB", or "ink" for none,
	// black on white and white on black.
	Accent string `json:"accent"`
	// Appearance is light or dark, or "system" to follow the Mac.
	Appearance string `json:"appearance"`
	// Borders is how the home board draws its lines: "straight", or
	// "twisted", bending as the logo's line does.
	Borders string `json:"borders"`
	// Skin is the interface's look as a whole: its paper and ink, faces,
	// corners and texture (Skins). "" is the first, paper.
	Skin string `json:"skin"`
	// LargeText enlarges this machine's text: to 125% on a desktop, to 大字
	// on a TV.
	LargeText bool `json:"largeText"`
	// SkinStill holds what moves in a skin still: falling snow, lights
	// that twinkle, a cursor that blinks. Moving, a skin paints the window
	// again many times a second while it is in use, which some machines
	// feel; still, it costs what a skin without motion does.
	SkinStill bool `json:"skinStill"`
	// HeroRoute is the route group the home's first card shows, to watch
	// its exit and change its node: "" is the default route (其他流量).
	// One that is gone shows the default route (Hero).
	HeroRoute string `json:"heroRoute,omitempty"`

	// Takeover: which entries the user wants. Whether they are actually in
	// effect is the status model's business, not stored here.
	SystemProxy bool `json:"systemProxy"`
	Tun         bool `json:"tun"`
	// Paused turns takeover off without forgetting the entries above.
	Paused bool `json:"paused"`
	// Gateway: this Mac is the LAN's gateway and DNS, through TUN. Like
	// the entries, it waits while takeover is paused or TUN is off.
	Gateway bool `json:"gateway"`
	// TunKeepDNS leaves the system's DNS servers alone under TUN. Unless
	// set, macOS's are pointed into TUN while it is on (sysdns), and on
	// Windows TUN's core stops queries to the others with the firewall
	// (strict-route): settings saved before this existed take them over too.
	TunKeepDNS bool `json:"tunKeepSystemDns"`
	// GatewayAuto: with the gateway on, bowel hands out the LAN's addresses
	// itself (DHCP), so that every device uses it without being set up.
	// Without it devices are pointed at the gateway by hand.
	GatewayAuto bool `json:"gatewayAuto,omitempty"`
	// GatewayAutoLAN is the LAN automatic was turned on for (its network,
	// router and the router's hardware address): bowel hands out addresses
	// nowhere else, so a laptop taken to another network offers itself to
	// nobody there.
	GatewayAutoLAN string `json:"gatewayAutoLan,omitempty"`
	// GatewayDevices are the devices of the gateway's LAN that have a route
	// of their own (devices.go).
	GatewayDevices []GatewayDevice `json:"gatewayDevices,omitempty"`

	Mode      string   `json:"mode"` // rule, global, direct
	MixedPort int      `json:"mixedPort"`
	AllowLan  bool     `json:"allowLan"`
	Bypass    []string `json:"bypass"`
	LogLevel  string   `json:"logLevel"`
	TestURL   string   `json:"testUrl"`
	// DownloadURL is the file a download test fetches through each node:
	// a big one, since a test reads for a few seconds.
	DownloadURL string `json:"downloadUrl,omitempty"`
	// WebDAVKeepBackups is how many timestamped copies a WebDAV backup
	// leaves in its folder, the newest: nil is the 20 every version before
	// it kept, 0 keeps them all.
	WebDAVKeepBackups *int `json:"webdavKeepBackups"`

	// RouteTargets are the sites a route is tested against, where the user
	// changed them from its defaults (TargetsOf).
	RouteTargets map[string][]routes.Target `json:"routeTargets,omitempty"`

	// Rules are the user's own, the newest first.
	Rules []routes.UserRule `json:"rules"`
	// Routing is what the user changed about route groups and services.
	Routing routes.Plan `json:"routing,omitzero"`
	// ImportedRouting is the provider whose own groups and rules are used
	// in place of Routing and Rules, which are kept for coming back; "" for
	// Moho's own routing.
	ImportedRouting string `json:"importedRouting,omitempty"`
	// CommonRegions are the country codes the 地区 row of every route group
	// leads with, in this order; none means the regions with the most nodes.
	// It only says what is shown: no group's range depends on it.
	CommonRegions []string `json:"commonRegions,omitempty"`

	// StartHidden: opened at login, Moho stays in the menu bar.
	StartHidden bool `json:"startHidden"`
	// Lightweight (轻量模式): closing the main window lets the whole
	// interface go, not only hides it, and opening it makes it anew
	// (#655). Computers only. Off unless asked for, and written when off
	// too: the settings tools know only the keys there are.
	Lightweight bool `json:"lightweight"`
	// TraySpeed: the rates stand beside the menu bar icon (in its tooltip
	// on Windows, whose tray has no text). Off unless asked for.
	TraySpeed bool `json:"traySpeed"`
	// TraySpeedTwoLines: on macOS those rates stand on two lines, upload
	// over download, which takes the menu bar less room (#188). Off, they
	// stand on one.
	TraySpeedTwoLines bool `json:"traySpeedTwoLines,omitempty"`
	// ToggleShortcut is the system-wide key that shows the main window, or
	// hides it when it is in front (#338), as an accelerator such as
	// "Ctrl+Alt+B" or "Super+Shift+Space". On the Mac ⌘⇧B by default
	// (DefaultToggleShortcut); "" for none, which is saved as such, so that
	// one taken away in 设置 stays away.
	ToggleShortcut string `json:"toggleShortcut"`

	// MCPPolicy is what happens when an agent asks, over MCP, to change
	// something: "ask" the user each time, "allow" it, or "deny" it.
	// Reading is always allowed. "" is ask.
	MCPPolicy string `json:"mcpPolicy"`

	// SubscriptionUserAgent identifies the client when downloading providers.
	SubscriptionUserAgent string `json:"subscriptionUserAgent,omitempty"`

	// Tailnet is a tailnet the core joins itself, where the Tailscale app
	// can't run beside bowel: Android lets one app at a time be the VPN.
	Tailnet Tailnet `json:"tailnet,omitzero"`

	// Nearby is this machine as the other Bowels on its network see it
	// (internal/nearby): its own, never exported.
	Nearby Nearby `json:"nearby,omitzero"`

	// Android. VPNExcluded is the packages whose traffic stays out of the
	// VPN (不走 Bowel 的 App). HideFromRecents keeps the app out of the
	// recent apps. NoBootStart leaves the VPN off after a restart, where it
	// otherwise comes back if it was on. NoNotifySpeed keeps the rates out
	// of the VPN's notification, which has always shown them: TraySpeed's
	// default, off, would have taken them away on an update.
	VPNExcluded     []string `json:"vpnExcluded,omitempty"`
	HideFromRecents bool     `json:"hideFromRecents,omitempty"`
	NoBootStart     bool     `json:"noBootStart,omitempty"`
	NoNotifySpeed   bool     `json:"noNotifySpeed,omitempty"`

	// iOS. VPNOnDemand has the system bring the VPN back by itself when the
	// network returns or changes (断线后自动接管), from the next time the
	// VPN is turned on.
	VPNOnDemand bool `json:"vpnOnDemand,omitempty"`

	// Core version manager (machine-local): channel is ""/"bundled",
	// "managed" (downloaded version CoreVersionID), or "custom"
	// (CoreCustomPath). CoreVariant picks v1/v2/v3/compatible on amd64.
	// SmartModel selects the LightGBM model for Smart groups ("none",
	// "standard", "middle", "large", or "custom" with SmartModelPath).
	CoreChannel    string `json:"coreChannel,omitempty"`
	CoreVersionID  string `json:"coreVersionId,omitempty"`
	CoreCustomPath string `json:"coreCustomPath,omitempty"`
	CoreVariant    string `json:"coreVariant,omitempty"`
	SmartModel     string `json:"smartModel,omitempty"`
	SmartModelPath string `json:"smartModelPath,omitempty"`
	FullGeoIP      bool   `json:"fullGeoIp,omitempty"`

	// The core's options, the 设置 window's; their keys sit at this level.
	core.Options
}

// Nearby is how this Bowel shows itself to the others nearby.
type Nearby struct {
	// ID tells this install apart, random and kept; made on first start.
	ID string `json:"id,omitempty"`
	// Name is what the others list; "" is the computer's own name.
	Name string `json:"name,omitempty"`
}

// Tailnet is the core's own Tailscale: a node of the tailnet that lives in
// the core (tsnet), with its state in the core's folder.
type Tailnet struct {
	On bool `json:"on"`
	// Hostname is the machine's name on the tailnet; "" leaves it to the
	// app, which can't read the phone's own name.
	Hostname string `json:"hostname,omitempty"`
	// AuthKey logs in without a browser. Once logged in it is not read
	// again: the state the core keeps is.
	AuthKey string `json:"authKey,omitempty"`
	// ControlURL is the control server, an http or https link: "" is
	// Tailscale's own, another a self-hosted one such as Headscale. A node
	// belongs to one, so changing it logs out (the app gives StateID anew).
	ControlURL string `json:"controlUrl,omitempty"`
	// Domain is where the tailnet's MagicDNS names live besides ts.net:
	// Headscale's base_domain, which the app can't ask the node for. Its
	// names go to the node in every mode, as ts.net's do.
	Domain string `json:"domain,omitempty"`
	// StateID names the folder of the node's state; a new one logs out.
	StateID string `json:"stateId,omitempty"`
	// AutoLogin starts the node when the VPN comes up, so the tailnet is
	// there without pressing 登录. Unset means on.
	AutoLogin *bool `json:"autoLogin,omitempty"`
	// AcceptRoutes takes the routes of the tailnet's subnet routers
	// (接受子网路由): the node accepts them, and the networks in Subnets go
	// to it ahead of the private networks' DIRECT. The app can't ask the node
	// which routes the tailnet approved, so the user lists them. Missing,
	// in settings saved before it, is off.
	AcceptRoutes bool `json:"acceptRoutes,omitempty"`
	// Subnets are the networks behind the subnet routers, IPv4 in CIDR
	// form as 192.168.50.0/24 (TidySubnets, subnetOf). Kept while
	// AcceptRoutes is off, and not used.
	Subnets []string `json:"subnets,omitempty"`
}

// AutoLogins is AutoLogin, on unless it was turned off.
func (t Tailnet) AutoLogins() bool { return t.AutoLogin == nil || *t.AutoLogin }

// Control is ControlURL as the core takes it: the node puts its paths
// after it ("/key?v="), so a slash at the end would make them "//key".
func (t Tailnet) Control() string { return strings.TrimRight(t.ControlURL, "/") }

func (t Tailnet) validate() error {
	host := ""
	if t.ControlURL != "" {
		u, err := url.Parse(t.ControlURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return errors.New(i18n.T("控制服务器要是 http 或 https 链接", "The control server must be an http or https link"))
		}
		host = strings.ToLower(u.Hostname())
	}
	switch k := t.AuthKey; {
	case k == "":
	case t.ControlURL == "" && !strings.HasPrefix(k, "tskey-"):
		// Tailscale's own keys all start so. Headscale's are hex, or
		// hskey-auth- in its newer versions.
		return errors.New(i18n.T("auth key 以 tskey- 开头", "An auth key starts with tskey-"))
	case strings.IndexFunc(k, unicode.IsSpace) >= 0:
		return errors.New(i18n.T("auth key 里不能有空格", "An auth key has no spaces"))
	}
	if d := strings.ToLower(t.Domain); d != "" {
		label := func(r rune) bool { return r != '.' && r != '-' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }
		if strings.Trim(d, ".") != d || strings.Contains(d, "..") || strings.ContainsFunc(d, label) {
			return errors.New(i18n.T("MagicDNS 域名的写法不对，例如 tail.example.com", "Malformed MagicDNS domain: write it as tail.example.com"))
		}
		// Its names go to the node, and the login page would too: the
		// node can't reach anything before it is logged in. Headscale
		// refuses such a base_domain itself.
		if host == d || strings.HasSuffix(host, "."+d) {
			return errors.New(i18n.T("MagicDNS 域名不能是控制服务器的域名或它的上级", "The MagicDNS domain can't be the control server's, or one above it"))
		}
	}
	for _, e := range t.Subnets {
		if strings.TrimSpace(e) == "" {
			continue // Tidy drops it
		}
		if _, err := subnetOf(e); err != nil {
			return err
		}
	}
	return nil
}

// Hero is the route group the home's first card shows: HeroRoute when it
// is one of ids, the routes there are now, and otherwise, none chosen or
// the group deleted since, the default route.
func (s Settings) Hero(ids []string) string {
	if s.HeroRoute != "" && slices.Contains(ids, s.HeroRoute) {
		return s.HeroRoute
	}
	return routes.Default
}

// Appearances are the choices of Appearance.
var Appearances = []string{"system", "light", "dark"}

// BuiltinSkins are the skin packs built into the app (skins/<id>/skin.json),
// in the order they are offered: the choices of Skin for what has no packs
// of its own, as the phone's bridge.
var BuiltinSkins = []string{"paper", "broadsheet", "phosphor", "neon", "blueprint", "sakura",
	"shanshui", "celadon", "dunhuang", "dusk", "aurora", "obsidian", "riso", "mrrobot", "machine", "samaritan", "christmas"}

// Skins are the choices of Skin: the built-in packs and those installed.
// The desktop sets them from its packs (SetSkins).
var Skins = slices.Clone(BuiltinSkins)

var skinsMu sync.RWMutex

// SetSkins sets the choices of Skin.
func SetSkins(ids []string) {
	skinsMu.Lock()
	Skins = slices.Clone(ids)
	skinsMu.Unlock()
}

// SkinIDs are the choices of Skin, now.
func SkinIDs() []string {
	skinsMu.RLock()
	defer skinsMu.RUnlock()
	return slices.Clone(Skins)
}

// KnownSkin says whether id is one of the choices of Skin.
func KnownSkin(id string) bool {
	skinsMu.RLock()
	defer skinsMu.RUnlock()
	return slices.Contains(Skins, id)
}

// BorderStyles are the choices of Borders.
var BorderStyles = []string{"straight", "twisted"}

// MCPPolicies are the choices of MCPPolicy.
var MCPPolicies = []string{"ask", "allow", "deny"}

// Policy is MCPPolicy, with "" as ask.
func (s Settings) Policy() string {
	if s.MCPPolicy == "" {
		return "ask"
	}
	return s.MCPPolicy
}

// policyRank orders the policies by what they let agents do.
var policyRank = map[string]int{"deny": 0, "ask": 1, "": 1, "allow": 2}

// PolicyLooser says whether going from the policy from to to lets agents
// do more. A value that is not a policy is not: Validate refuses it.
func PolicyLooser(from, to string) bool {
	f, ok1 := policyRank[from]
	t, ok2 := policyRank[to]
	return ok1 && ok2 && t > f
}

// LogLevels are the core's log levels.
var LogLevels = []string{"debug", "info", "warning", "error", "silent"}

var Defaults = Settings{
	Language:              "zh",
	Accent:                "#DDFB4C",
	Appearance:            "system",
	Borders:               "straight",
	Skin:                  "paper",
	MCPPolicy:             "ask",
	SubscriptionUserAgent: "clash.meta/v1.19.34",
	ToggleShortcut:        DefaultToggleShortcut(runtime.GOOS),
	SystemProxy:           true,
	Paused:                true,
	Mode:                  "rule",
	MixedPort:             7899,
	Bypass:                []string{"localhost", "127.0.0.1", "*.local", "169.254/16", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "timestamp.apple.com"},
	LogLevel:              "info",
	TestURL:               "http://cp.cloudflare.com/generate_204",
	DownloadURL:           "https://speed.cloudflare.com/__down?bytes=50000000",
	Options:               core.DefaultOptions,
}

// DefaultToggleShortcut is the shortcut that shows the window until one
// is recorded: ⌘⇧B on the Mac. Elsewhere none, as Ctrl and Win with
// Shift+B are taken there by browsers and the system.
func DefaultToggleShortcut(goos string) string {
	if goos == "darwin" {
		return "Shift+Super+B"
	}
	return ""
}

type Store struct {
	path string
	mu   sync.Mutex
	s    Settings
	gen  uint64 // counts changes
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// A clone: decoding reuses the lists' arrays, which must not be Defaults'.
	st := &Store{path: filepath.Join(dir, "settings.json"), s: Defaults.Clone()}
	b, err := os.ReadFile(st.path)
	if err != nil {
		b = []byte("{}") // no file yet: the defaults
	}
	if st.s, err = Decode(b); err != nil {
		// What could not be read is the defaults from here on, and the
		// next save writes them over the file: keep what it held.
		log.Println("settings: unreadable, kept as", filepath.Base(brokenPath(st.path))+":", err)
		_ = os.WriteFile(brokenPath(st.path), b, 0o600)
	}
	return st, nil
}

// brokenPath is where a settings file that could not be read is kept.
func brokenPath(path string) string {
	return strings.TrimSuffix(path, ".json") + ".broken.json"
}

// Decode is the settings a settings.json holds: what it leaves out is the
// default, and what older versions wrote is brought up to date. With an
// error it is still the settings as far as they could be read.
func Decode(b []byte) (Settings, error) {
	s := Defaults.Clone()
	err := json.Unmarshal(b, &s)
	s.IPv6 = migrateIPv6(b, s.IPv6)
	if s.Language == "" {
		s.Language = Defaults.Language
	}
	if s.Accent == "" {
		s.Accent = Defaults.Accent
	}
	if s.Appearance == "" {
		s.Appearance = Defaults.Appearance
	}
	if s.Borders == "" {
		s.Borders = Defaults.Borders
	}
	if s.Skin == "" {
		s.Skin = Defaults.Skin
	}
	if s.MixedPort == 0 {
		s.MixedPort = Defaults.MixedPort
	}
	if s.Mode == "" {
		s.Mode = Defaults.Mode
	}
	if s.TestURL == "" {
		s.TestURL = Defaults.TestURL
	}
	if s.DownloadURL == "" {
		s.DownloadURL = Defaults.DownloadURL
	}
	if slices.Equal(s.Nameservers, []string{"https://cloudflare-dns.com/dns-query", "https://dns.google/dns-query"}) {
		s.Nameservers = slices.Clone(core.DefaultNameservers)
	}
	if slices.Equal(s.DefaultNameservers, []string{"1.1.1.1", "8.8.8.8"}) {
		s.DefaultNameservers = slices.Clone(core.DefaultOptions.DefaultNameservers)
	}
	if s.LogLevel == "" {
		s.LogLevel = Defaults.LogLevel
	}
	s.Options.Fill()
	return s, err
}

// takeMachine makes s's settings of the machine those of from: what
// depends on the computer bowel runs on, or decides who reaches it, and so
// has no business in a configuration carried to another. They are the
// takeover and the gateway, the ports and the LAN's access, the interface
// and the TUN device's name, the developer networks, the dashboards'
// controller, what agents may change, the tailnet node, whose key is this
// device's, 轻量模式, and the global shortcut. The rest travels (see the test's
// list of every key).
func (s *Settings) takeMachine(from Settings) {
	from = from.Clone()
	s.SystemProxy, s.Tun, s.Paused, s.Gateway = from.SystemProxy, from.Tun, from.Paused, from.Gateway
	s.GatewayAuto, s.GatewayAutoLAN, s.GatewayDevices = from.GatewayAuto, from.GatewayAutoLAN, from.GatewayDevices
	s.WebDAVKeepBackups = from.WebDAVKeepBackups // goes with webdav.json, which stays on this machine
	s.MixedPort, s.AllowLan = from.MixedPort, from.AllowLan
	s.MCPPolicy = from.MCPPolicy
	s.HTTPPort, s.SocksPort, s.ExtraPorts = from.HTTPPort, from.SocksPort, from.ExtraPorts
	s.Authentication, s.LanAllowedIPs = from.Authentication, from.LanAllowedIPs
	s.Interface, s.TunDevice = from.Interface, from.TunDevice
	s.DevOff, s.DevOffScenarios, s.DevExtra = from.DevOff, from.DevOffScenarios, from.DevExtra
	s.ExtController, s.ExtSecret = from.ExtController, from.ExtSecret
	s.Tailnet = from.Tailnet
	s.Nearby = from.Nearby
	s.ToggleShortcut = from.ToggleShortcut // the keyboard's and the system's: ⌘ is Win elsewhere
	s.LargeText = from.LargeText
	s.Lightweight = from.Lightweight // what this machine's memory bears
	s.SkinStill = from.SkinStill     // what this machine's GPU and the user's patience bear
	// This phone's apps and its own choices.
	s.VPNExcluded, s.HideFromRecents, s.NoBootStart = from.VPNExcluded, from.HideFromRecents, from.NoBootStart
	s.NoNotifySpeed = from.NoNotifySpeed
	s.VPNOnDemand = from.VPNOnDemand
	s.CoreChannel, s.CoreVersionID, s.CoreCustomPath = from.CoreChannel, from.CoreVersionID, from.CoreCustomPath
	s.CoreVariant, s.SmartModel, s.SmartModelPath = from.CoreVariant, from.SmartModel, from.SmartModelPath
	s.FullGeoIP = from.FullGeoIP
}

// Portable is s as it is exported: the settings of the machine are the
// defaults, so the file says nothing of them.
func Portable(s Settings) Settings {
	s = s.Clone()
	s.takeMachine(Defaults)
	return s
}

// KeepMachine is imported as it is used on this machine: local's settings
// of the machine stay.
func KeepMachine(local, imported Settings) Settings {
	imported = imported.Clone()
	imported.takeMachine(local)
	return imported
}

// migrateIPv6 turns the true of a file from before the modes into Auto:
// the whole file is written on every save, so true says nothing of what the
// user wanted, and it was what broke networks without IPv6. On is saved as
// "on", so this happens once.
func migrateIPv6(file []byte, mode core.IPv6Mode) core.IPv6Mode {
	var old struct {
		IPv6 json.RawMessage `json:"ipv6"`
	}
	if json.Unmarshal(file, &old) == nil && string(old.IPv6) == "true" {
		return core.IPv6Auto
	}
	return mode
}

// Gen counts the changes so far.
func (st *Store) Gen() uint64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.gen
}

func (st *Store) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.Clone()
}

// Clone is a copy that shares nothing with s.
func (s Settings) Clone() Settings {
	s.Bypass = slices.Clone(s.Bypass)
	s.Rules = slices.Clone(s.Rules)
	s.Routing = s.Routing.Clone()
	s.CommonRegions = slices.Clone(s.CommonRegions)
	s.GatewayDevices = slices.Clone(s.GatewayDevices)
	s.VPNExcluded = slices.Clone(s.VPNExcluded)
	if s.WebDAVKeepBackups != nil {
		n := *s.WebDAVKeepBackups
		s.WebDAVKeepBackups = &n
	}
	s.Tailnet.Subnets = slices.Clone(s.Tailnet.Subnets)
	if s.Tailnet.AutoLogin != nil {
		on := *s.Tailnet.AutoLogin
		s.Tailnet.AutoLogin = &on
	}
	s.Options = s.Options.Clone()
	if s.RouteTargets != nil {
		m := make(map[string][]routes.Target, len(s.RouteTargets))
		for id, t := range s.RouteTargets {
			m[id] = slices.Clone(t)
		}
		s.RouteTargets = m
	}
	return s
}

// TargetsOf is what route id is tested against, its main target first: the
// user's list, or the route's defaults. The default route's main target is
// the test URL of the settings, and so is that of a group the user made.
func (s Settings) TargetsOf(id string) []routes.Target {
	if t := s.RouteTargets[id]; len(t) > 0 {
		return slices.Clone(t)
	}
	t := routes.DefaultTargets(id)
	if id == routes.Default || len(t) == 0 && id != "direct" && id != routes.Reject { // a group the user made has only this
		if main, err := routes.ParseTarget(s.TestURL); err == nil {
			t = append([]routes.Target{main}, t...)
		} else if id != routes.Default {
			t = routes.DefaultTargets(routes.Default)
		}
	}
	return t
}

// Update changes the settings with fn and saves them.
func (st *Store) Update(fn func(*Settings)) (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	fn(&st.s)
	st.gen++
	b, _ := json.MarshalIndent(st.s, "", "  ")
	return st.s.Clone(), writeAtomic(st.path, b)
}

// writeAtomic replaces the file whole, so that quitting or restarting in the
// middle of a save leaves the old settings and not half of the new ones.
func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ResetCore puts the core's options back to Moho's defaults. What decides
// who reaches Moho stays: the takeover, the mode, the ports, the LAN's
// access and the dashboards' controller; so does the language.
func (s *Settings) ResetCore() {
	d := Defaults.Clone()
	keep := s.Options
	s.LogLevel, s.TestURL, s.DownloadURL, s.Bypass, s.Options = d.LogLevel, d.TestURL, d.DownloadURL, d.Bypass, d.Options
	s.RouteTargets = nil
	s.HTTPPort, s.SocksPort, s.Authentication, s.LanAllowedIPs = keep.HTTPPort, keep.SocksPort, keep.Authentication, keep.LanAllowedIPs
	s.ExtraPorts = keep.ExtraPorts
	s.ExtController, s.ExtSecret = keep.ExtController, keep.ExtSecret
}

// Validate says what is wrong with s, in words for the interface.
func (s Settings) Validate() error {
	if !i18n.Known(s.Language) {
		return fmt.Errorf(i18n.T("未知语言: %s", "Unknown language: %s"), s.Language)
	}
	if !ValidAccent(s.Accent) {
		return fmt.Errorf(i18n.T("主题色要写成 #RRGGBB: %s", "The theme color must be #RRGGBB: %s"), s.Accent)
	}
	if !slices.Contains(Appearances, s.Appearance) {
		return fmt.Errorf(i18n.T("未知外观: %s", "Unknown appearance: %s"), s.Appearance)
	}
	if s.Skin != "" && !KnownSkin(s.Skin) { // "" is paper
		return fmt.Errorf(i18n.T("未知皮肤: %s", "Unknown skin: %s"), s.Skin)
	}
	if s.Borders != "" && !slices.Contains(BorderStyles, s.Borders) { // "" is straight
		return fmt.Errorf(i18n.T("未知边框样式: %s", "Unknown border style: %s"), s.Borders)
	}
	if s.MCPPolicy != "" && !slices.Contains(MCPPolicies, s.MCPPolicy) { // "" is ask
		return fmt.Errorf(i18n.T("未知的 agent 变更策略: %s", "Unknown agent change policy: %s"), s.MCPPolicy)
	}
	if s.MixedPort < 1 || s.MixedPort > 65535 {
		return errors.New(i18n.T("端口要在 1 到 65535 之间", "The port must be between 1 and 65535"))
	}
	if !slices.Contains(LogLevels, s.LogLevel) {
		return fmt.Errorf(i18n.T("未知日志级别: %s", "Unknown log level: %s"), s.LogLevel)
	}
	if u, err := url.Parse(s.TestURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New(i18n.T("测速地址要是 http 或 https 链接", "The test URL must be an http or https link"))
	}
	if u, err := url.Parse(s.DownloadURL); s.DownloadURL != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "") {
		return errors.New(i18n.T("下载测速文件要是 http 或 https 链接", "The download test file must be an http or https link"))
	}
	if s.WebDAVKeepBackups != nil && *s.WebDAVKeepBackups < 0 {
		return errors.New(i18n.T("保留备份数量需为 0 或更大", "Backups to keep must be 0 or more"))
	}
	if strings.ContainsAny(s.Tailnet.Hostname, " \t./\\:") {
		return errors.New(i18n.T("设备名只能用字母、数字和连字符", "The device name may only have letters, digits and hyphens"))
	}
	if err := s.Tailnet.validate(); err != nil {
		return err
	}
	if err := validDevices(s.GatewayDevices); err != nil {
		return err
	}
	for _, b := range s.Bypass {
		if strings.ContainsAny(b, " \t,;") {
			return fmt.Errorf(i18n.T("不走代理的写法不对: %s", "Malformed bypass entry: %s"), b)
		}
	}
	// Every listener on a port of its own.
	ports := map[int]bool{s.MixedPort: true}
	for _, p := range append([]int{s.HTTPPort, s.SocksPort, s.ExtPort()}, s.ExtraPortNumbers()...) {
		if p > 0 && ports[p] {
			return fmt.Errorf(i18n.T("端口 %d 用了两次", "Port %d is used twice"), p)
		}
		ports[p] = true
	}
	if err := s.Routing.Check(); err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, r := range routes.Build(s.Routing, nil) {
		ids[r.ID] = true
	}
	for i, r := range s.Rules {
		if err := r.Valid(); err != nil {
			return err
		}
		if !ids[r.Route] {
			return fmt.Errorf(i18n.T("规则 %s 指向不存在的路由", "Rule %s points at a route that doesn't exist"), r.Value)
		}
		if slices.ContainsFunc(s.Rules[:i], r.Same) {
			return fmt.Errorf(i18n.T("规则 %s 重复了", "Rule %s is there twice"), r.Value)
		}
	}
	for id, list := range s.RouteTargets {
		if !ids[id] {
			return fmt.Errorf(i18n.T("路由 %s 不能设置测速站点", "Route %s can't have test sites"), id)
		}
		if err := routes.ValidTargets(id, list); err != nil {
			return err
		}
	}
	return s.Options.Validate()
}

// SplitList is the entries of a list typed as text: separated by commas,
// spaces or lines, with the empty ones left out.
func SplitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' || r == ';' || unicode.IsSpace(r) })
}

// ValidAccent says whether a is a theme color: "ink", or "#" and six hex
// digits.
func ValidAccent(a string) bool {
	if a == "ink" {
		return true
	}
	if len(a) != 7 || a[0] != '#' {
		return false
	}
	for _, c := range a[1:] {
		if !unicode.Is(unicode.ASCII_Hex_Digit, c) {
			return false
		}
	}
	return true
}
