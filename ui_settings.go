package main

// 设置: Moho's and the core's options, in a window of their own. Each change is
// checked, saved and applied at once (the core reloads its config); there
// is no Save button. While a change is on its way the window shows it as
// made (u.over), and goes back if the core refuses it.
//
// The window's view runs once. It reads the same snapshot and settings as
// the main window, in bindings: each option follows what is shown
// (u.shownSettings), and the window's tree is made anew only when its look
// or its language changes. Its page is made anew when another page is
// chosen or the search's words change.

import (
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/uwploop"
)

type settingsUI struct {
	// win is the open settings window, nil when closed. Set and cleared on
	// the main thread, read from the goroutines that redraw it.
	win atomic.Pointer[mygo.Window]
	// fields are the text and list options' edits, by the option's key.
	fields map[string]*optField
	// closing: the window is closing, and the edits it held are being kept.
	closing bool
	// toasts are what the settings window says next, as it comes.
	toasts *ui.Signal[[]string]
	// section is the page the sidebar has chosen.
	section *ui.Signal[string]
	// winSec: at a phone's width, the page the window shows over its list,
	// "" the list (ui_phone_settings.go).
	winSec *ui.Signal[string]
	// query is the sidebar's search; while it holds words the pane shows
	// the options of every section that match them, in place of section.
	query *ui.Signal[string]
	pane  ui.Element // the section shown, for a remote to go into
	// find is the search field, while it shows.
	find ui.Element
	// lit is what a jump from the search lights up on its page, taken by
	// the page as it is made.
	lit *optLight
	// scrolls are where each page was scrolled, by its key: they keep it
	// as the window's tree is made anew (another skin, a theme color).
	scrolls map[string]*ui.ScrollState
	// uwp is how many of Windows' packaged apps may reach the proxy, nil
	// until read; uwpReading while it is (ui_uwp.go).
	uwp        *ui.Signal[*uwploop.Status]
	uwpReading bool
	// rec is the global shortcut being recorded (ui_hotkey.go).
	rec hotkeyRec
	// busy lists the actions running, by their button's key.
	busy *ui.Signal[map[string]bool]
	// outside counts the changes to what the settings show that no signal
	// holds, as the agents' log or the tailnet's state (settingsRedraw).
	outside *ui.Signal[int]
	// tn is the Tailscale page's own state (ui_tailnet.go).
	tn tailnetUI
	// opened counts the times a test's UI, which has no app and so no
	// windows, was asked to open the window.
	opened int
}

func newSettingsUI() settingsUI {
	first := ""
	if len(settingsSections) > 0 {
		first = settingsSections[0].id
	}
	return settingsUI{
		toasts:  ui.NewSignalFunc([]string(nil), nil),
		section: ui.NewSignal(first),
		winSec:  ui.NewSignal(""),
		query:   ui.NewSignal(""),
		uwp:     ui.NewSignal[*uwploop.Status](nil),
		rec:     hotkeyRec{on: ui.NewSignal(false), hint: ui.NewSignal("")},
		busy:    ui.NewSignalFunc(map[string]bool(nil), maps.Equal),
		outside: ui.NewSignal(0),
		tn:      tailnetUI{busy: ui.NewSignal(false), copy: ui.NewSignal(""), logOpen: ui.NewSignal(false), confirm: ui.NewSignal(false)},
	}
}

// openSettings brings up the settings window, opening it the first time.
// On the main thread.
func (u *UI) openSettings() {
	// A phone's system: settings are a tab of the one window
	// (ui_phone_settings.go), not a window of their own; only the first
	// run, with no tabs yet, opens it.
	if onMobile && !u.setup.on.Peek() {
		u.page.Set("settings")
		return
	}
	if w := u.set.win.Load(); w != nil {
		w.Show()
		w.Focus()
		return
	}
	if u.app == nil {
		u.set.opened++
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("设置", "Settings"), Width: 760, Height: 660, MinWidth: 680, MinHeight: 440,
		TitleBarStyle: mygo.TitleBarHidden, StateKey: "settings",
		TrafficLightPosition: &mygo.Point{X: 18, Y: 18},
		TitleBarHeight:       50, // as the main window: the controls fill the bar on Windows and Linux
		BackgroundColor:      "light-dark(#f6f4ef, #171615)",
		DisableMinimize:      true, DisableFullScreen: true,
		Content: ui.View(u.settingsView),
	})
	u.set.win.Store(w)
	// Another client may have taken clash:// while the window was away.
	w.OnFocus(func() { go u.app.readClashLinks() })
	w.OnClosed(func() {
		u.set.win.CompareAndSwap(w, nil)
		if !u.app.isQuitting() {
			u.keepEdits() // closing the window is done with the field too
		}
		u.set.fields = nil
		u.endHotkeyRec()
		u.app.syncDock()
	})
	u.app.syncDock()
	w.Focus()
	mygo.App.Focus()
}

// settingsRedraw tells the settings that what they show of the app outside
// the snapshot has changed: the options reading it (settingsOutside) read
// it again. Safe from any goroutine.
func (u *UI) settingsRedraw() {
	u.settingsUpdate(func() { u.set.outside.Update(func(n int) int { return n + 1 }) })
}

// settingsOutside follows settingsRedraw, in a binding that reads what the
// app keeps outside the snapshot.
func (u *UI) settingsOutside() { u.set.outside.Get() }

// settingsUpdate runs fn on the main thread, in the settings window or
// else the main one.
func (u *UI) settingsUpdate(fn func()) {
	if w := u.set.win.Load(); w != nil {
		w.Update(fn)
	} else if u.win != nil {
		u.win.Update(fn)
	}
}

func (u *UI) settingsToast(msg string) {
	u.settingsUpdate(func() { u.setToast(msg) })
}

// setToast adds msg to what the settings say. On the main thread.
func (u *UI) setToast(msg string) {
	u.set.toasts.Update(func(m []string) []string { return append(slices.Clone(m), msg) })
}

// showSetToasts shows the settings' toasts in the window being made, as
// they come.
func (u *UI) showSetToasts() {
	c := ui.Current()
	ui.Watch(func() int { return len(u.set.toasts.Get()) }, func(n, _ int) {
		if n == 0 {
			return
		}
		for _, m := range u.set.toasts.Peek() {
			c.Toast(m)
		}
		u.set.toasts.Set(nil)
	})
}

// optField is a text or list option's edit: what is typed, and how to
// keep it should the window close (or a TV's panel go) before the field is
// left.
type optField struct {
	text *ui.Signal[string]
	list *ui.Signal[[]string]
	keep func()
	// init: the field has been given its first value (webdavRows).
	init bool
}

// texts is what the text fields hold, by their keys, for work done off
// the main thread. On the main thread.
func (s *settingsUI) texts() map[string]string {
	m := make(map[string]string, len(s.fields))
	for k, f := range s.fields {
		m[k] = f.text.Peek()
	}
	return m
}

func (s *settingsUI) field(key string) *optField {
	if s.fields == nil {
		s.fields = map[string]*optField{}
	}
	f := s.fields[key]
	if f == nil {
		f = &optField{text: ui.NewSignal(""), list: ui.NewSignalFunc([]string(nil), slices.Equal)}
		s.fields[key] = f
	}
	return f
}

// setOpt changes an option: at once on the page, and in the app. When the
// app is done the page shows the settings as saved, kept or not.
func (u *UI) setOpt(fn func(*settings.Settings)) { u.setOptThen(fn, nil) }

// setOptThen is setOpt, and then, off the main thread and once the change
// is saved and applied, after. As changeRouting, but what goes wrong is
// said in the settings.
func (u *UI) setOptThen(fn func(*settings.Settings), after func()) {
	next := u.shownSettings().Clone()
	fn(&next)
	u.over.Set(&next)
	u.overSeq++
	if u.app == nil { // a test's UI, with no app behind it
		return
	}
	seq := u.overSeq
	go func() {
		err := u.app.updateSettings(fn)
		if err == nil && after != nil {
			after()
		}
		saved := u.app.settings.Get()
		u.settingsUpdate(func() {
			u.snap.Update(func(s *Snapshot) { s.Settings = saved })
			if u.overSeq == seq {
				u.over.Set(nil)
			}
			if err != nil {
				u.setToast(err.Error())
			}
		})
	}()
}

// mirror is a signal holding what get says, for a control the user
// changes: a value of the user's that get does not say goes to set, and
// what get says next comes back to it, the value saved or the one the app
// kept when it refused the change. It follows get each time that is
// worked out again, not only when it changes (appSwitch's): refused, get
// says what it said before.
func mirror[T comparable](get func() T, set func(T)) *ui.Signal[T] {
	s := ui.NewSignal(ui.Untrack(get))
	ui.WatchFunc(get, func(v, _ T) { s.Set(v) }, nil)
	ui.Watch(s.Get, func(v, _ T) {
		if v != ui.Untrack(get) {
			set(v)
		}
	})
	return s
}

// strOf is s, a value or a binding, as a function.
func strOf[S string | func() string](s S) func() string {
	if f, ok := any(s).(func() string); ok {
		return f
	}
	v := any(s).(string)
	return func() string { return v }
}

// gear is the settings icon (Lucide's, ISC licence).
var gear = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/></svg>`))

// settingsButton is the title bar's last control: a gear and its name. It
// opens the settings window. On a TV, which has no keys for its shortcut,
// it takes the remote's focus as the TV's other controls do (tvFocusRoom).
func (u *UI) settingsButton(p *pal) ui.Element {
	b := ui.ButtonBase().Key("settings")
	col := ctlFrame(b, p, ctlQuiet, ctlS)
	word := ctlQuietWord(p)
	if tvMode() {
		tvFocusRoom(b, p)
	} else {
		b.Tooltip(i18n.T("设置", "Settings") + " " + shortcutLabel(","))
	}
	b.Style(style.Gap(5))
	return b.OnClick(u.openSettings).Children(func() {
		ui.Icon(gear).Style(style.Width(ctlIcon), style.Height(ctlIcon), style.TextColor(col), word)
		p.word(i18n.T("设置", "Settings")).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(col), word)
	})
}

// ---- The window ----

// setLook is what a window's tree is made from: the look, and the
// language, which its words are written in as they are made.
type setLook struct {
	look
	lang  string
	large bool
}

// setLookIn is the look of the window whose theme is theme, followed. It
// reads theme, not ui.Current: the snapshot may change from another
// window's update, or from none (look's).
func (u *UI) setLookIn(theme func() *ui.Theme) setLook {
	s := u.shownSettings()
	return setLook{look{s.Skin, s.Accent, s.SkinStill, theme().Dark}, s.Language, (!onMobile || tvMode()) && s.LargeText}
}

func (u *UI) settingsView() {
	c := ui.Current()
	u.showSetToasts()
	u.settingsKeys()
	ui.DynamicOn(func() setLook { return u.setLookIn(c.Theme) }, func(lk setLook) {
		lk.use()
		settingsTheme(lk.large && !tvNative())
		p := windowPal(palette())
		c.Root().Style(style.CaretColor(p.ink))
		ui.DynamicOn(onPhone, func(phone bool) {
			if phone {
				u.phoneSettingsWindow(p)
				return
			}
			u.settingsPane(p, false)
		})
	})
}

// settingsKeys are the settings window's keys: ⌘W closes it, ⌘F goes to
// the search, while no shortcut is being recorded, whose keys they would
// be; Escape clears a search, then (on a phone's width) goes back to the
// list, then closes the window as ⌘W does. Not in a text field, whose edit
// is kept only as the focus leaves it; the search field, focused, clears
// itself on Escape.
func (u *UI) settingsKeys() {
	c := ui.Current()
	ui.Show(func() bool { return !u.set.rec.on.Get() }, func() {
		ui.Shortcut(ui.Cmd, ui.KeyW, func() { u.closeWin(&u.set.win) })
		ui.Shortcut(ui.Cmd, ui.KeyF, func() {
			if u.set.find.Valid() {
				u.set.find.Focus()
			}
		})
	})
	escAway(func() {
		// A TV's window opens with the focus on the search field, which
		// takes no Back while it is empty: Android's own back would then
		// put the whole app away, with the settings still open in it.
		onEmptyFind := tvMode() && u.set.query.Peek() == "" && u.set.find.Valid() && u.set.find.Focused()
		switch {
		case u.set.rec.on.Peek(): // as the recording takes it
			u.endHotkeyRec()
		case c.FocusTakesText() && !onEmptyFind:
		case u.set.query.Peek() != "":
			u.set.query.Set("")
		case u.set.winSec.Peek() != "" && ui.Untrack(onPhone): // a phone's back: to the list first
			u.set.winSec.Set("")
		default:
			u.closeWin(&u.set.win)
		}
	})
}

// settingsTheme is applyTheme for the settings: it rings what has the
// keyboard focus in the ink, a little out from its edge. The theme's ring
// is the accent, which a switch that is on is filled with, and there the
// ring would vanish.
func settingsTheme(large bool) {
	k := skinByID(themeSkin)
	var ts [2]*ui.Theme
	for i, p := range []*pal{k.pal(false), k.pal(true)} {
		if p.accentOf != themeAccent {
			p.setAccent(themeAccent)
		}
		t := themeOf(p, large)
		t.Focus, t.FocusRingWidth, t.FocusRingOffset = p.ink.Alpha(.75), 2, 2
		ts[i] = t
	}
	ui.Current().SetThemes(ts[0], ts[1])
}

// settingsPane is the sections' sidebar and the chosen one's options: the
// settings window, or (page) the main window's 设置 page, on an Android
// tablet or a phone turned wide, where they have no window of their own.
func (u *UI) settingsPane(p *pal, page bool) {
	padX := func() float32 {
		if flat(p) || settingsNarrow() && (!page || onPad()) {
			return padGutter
		}
		return 26
	}
	titleSize := float32(textSection)
	if onPad() {
		titleSize = textPage
	}
	row := ui.Row().Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch))
	if page {
		row.Key("settings-page").Style(style.BorderColor(p.hair2), ruleT(p))
	} else {
		row.Style(style.Background(p.paper))
	}
	row.Children(func() {
		u.settingsSidebar(p, page)
		pane := remoteRegion(ui.Column(), ui.FocusRegion{Direct: true, Flow: true}).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		u.set.pane = pane
		pane.Children(func() {
			// The pane's title; in the window, in the title bar, which it
			// drags by.
			head := ui.Row().Style(style.NoShrink(true), style.Gap(12), style.Align(style.Center), style.PaddingLeft(padX))
			if page {
				head.Style(style.Height(56), style.PaddingRight(padX))
				if onPad() { // in line with the words in the cards
					head.Style(style.PaddingLeft(func() float32 { return padX() + optCardX }))
				}
			} else {
				c := ui.Current()
				head.Style(style.Height(titleBarHeight), style.PaddingRight(func() float32 { return c.TitleBar().Get().Right + padX() })).DragWindow()
			}
			head.Children(func() {
				disp(ui.Text(func() string {
					if u.searchingNow() {
						return i18n.T("搜索", "Search")
					}
					return u.settingsSection().name()
				}), p).Style(style.FontSize(titleSize), style.FontWeight(600), style.TextColor(p.ink), style.Grow(1))
				if !page {
					ui.Show(func() bool { return u.settingsSection().id == "nearby" && !u.searchingNow() }, func() { u.nearbyNetChip(p) })
				}
				ui.Show(func() bool { return u.pending("settings") }, func() {
					shimmer(ui.Text(i18n.T("正在应用…", "Applying…")).Style(style.FontSize(textMeta), style.FontWeight(500), style.TextColor(p.mute)), true, p)
				})
			})
			u.settingsBody(p, page, padX)
		})
		if !page {
			skinDeco(p, "settings")
		}
	})
}

// searchKey is the search's words, as the pane is made from them: a space
// more or a letter's case makes the same results.
func (u *UI) searchKey() string { return strings.Join(searchWords(u.set.query.Get()), " ") }

// searchingNow says whether the pane shows search results, followed.
func (u *UI) searchingNow() bool { return u.searchKey() != "" }

// settingsBody is the pane's scrolling options: the chosen section's, or
// the search's results. Either is made anew as the section or the words
// change.
func (u *UI) settingsBody(p *pal, page bool, padX func() float32) {
	type at struct{ sec, words string }
	ui.DynamicOn(func() at { return at{u.settingsSection().id, u.searchKey()} }, func(k at) {
		scroll := k.sec
		if k.words != "" {
			scroll = "search"
		}
		if page {
			scroll = "set:" + scroll
		}
		ui.ScrollView().Key(scroll).TrackScroll(u.set.scrollOf(scroll)).
			Style(style.Grow(1), style.PaddingTop(0), style.PaddingBottom(24), style.PaddingLeft(padX), style.PaddingRight(padX)).Children(func() {
			s := ui.Untrack(u.shownSettings)
			if k.words != "" {
				u.searchResults(p, strings.Fields(k.words))
				return
			}
			sec := sectionByID(k.sec)
			optLit = u.set.lighting(sec.id)
			defer func() { optLit = nil }()
			ui.Column().Children(func() { sec.body(u, p, s) })
		})
	})
}

// scrollOf is where the page keyed key was scrolled.
func (s *settingsUI) scrollOf(key string) *ui.ScrollState {
	if s.scrolls == nil {
		s.scrolls = map[string]*ui.ScrollState{}
	}
	st := s.scrolls[key]
	if st == nil {
		st = ui.NewScrollState()
		s.scrolls[key] = st
	}
	return st
}

// settingsSection is a page of the settings window, as the sidebar lists it.
// Its body makes its options: s is the settings as the page is made, for
// what stays as long as the page does (the skin, the theme color, whose
// change makes the window anew); what changes is read in bindings, from
// u.shownSettings.
type settingsSection struct {
	id, zh, en string
	icon       *ui.SVG
	body       func(u *UI, p *pal, s settings.Settings)
}

func (sec settingsSection) name() string { return i18n.T(sec.zh, sec.en) }

// settingsSections is filled in init: its bodies reach the window that
// lists it, which a variable's initializer may not.
var settingsSections []settingsSection

func init() {
	all := []settingsSection{
		{"general", "通用", "General", icon(`<path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0"/><circle cx="16" cy="6" r="2"/><circle cx="10" cy="12" r="2"/><circle cx="18" cy="18" r="2"/>`), (*UI).generalSection},
		{"look", "外观", "Appearance", icon(`<path d="M12 3a9 9 0 1 0 0 18c1.1 0 2-.9 2-2 0-.5-.2-1-.5-1.3-.3-.4-.5-.8-.5-1.3 0-1.1.9-2 2-2h2.4A4.6 4.6 0 0 0 21 9.8C21 6 17 3 12 3z"/><circle cx="7.5" cy="11" r="1.2"/><circle cx="10.5" cy="7" r="1.2"/><circle cx="15.5" cy="7.5" r="1.2"/>`), (*UI).lookSection},
		{"inbound", "入站", "Inbound", icon(`<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4"/>`), (*UI).inboundSection},
		{"core", "内核", "Core", icon(`<rect x="5" y="5" width="14" height="14" rx="2"/><rect x="9" y="9" width="6" height="6" rx="1"/><path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3"/>`), (*UI).coreSection},
		{"dns", "DNS", "DNS", icon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14 14 0 0 1 0 18a14 14 0 0 1 0-18z"/>`), (*UI).dnsSection},
		{"sniffer", "嗅探", "Sniffing", icon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/><path d="M8 11h6"/>`), (*UI).snifferSection},
		{"tun", "TUN", "TUN", icon(`<path d="M12 3 3 8l9 5 9-5-9-5z"/><path d="m3 13 9 5 9-5"/>`), (*UI).tunSection},
		{"devnet", "开发者网络", "Developer networks", icon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 9 3 3-3 3"/><path d="M13 15h4"/>`), (*UI).devnetSection},
		{"geo", "GeoData", "GeoData", icon(`<circle cx="12" cy="12" r="9"/><path d="M3.6 9h16.8M3.6 15h16.8"/><path d="M12 3c2.5 2.7 3.8 5.7 3.8 9s-1.3 6.3-3.8 9c-2.5-2.7-3.8-5.7-3.8-9S9.5 5.7 12 3z"/>`), (*UI).geoSection},
		{"controller", "外部控制", "Controller", icon(`<rect x="3" y="4" width="18" height="14" rx="2"/><path d="M7 9l3 3-3 3M12 15h5"/>`), (*UI).controllerSection},
		{"mcp", "MCP", "MCP", icon(`<path d="M12 8V4H8"/><rect x="4" y="8" width="16" height="12" rx="2"/><path d="M2 14h2M20 14h2M9 13v2M15 13v2"/>`), (*UI).mcpSection},
		{"nearby", "附近的 Bowel", "Nearby", icon(`<circle cx="12" cy="12" r="2"/><path d="M7.8 7.8a6 6 0 0 0 0 8.4M16.2 7.8a6 6 0 0 1 0 8.4M4.9 4.9a10 10 0 0 0 0 14.2M19.1 4.9a10 10 0 0 1 0 14.2"/>`), (*UI).nearbySection},
		{"backup", "备份与恢复", "Backup & restore", icon(`<path d="M7 18a4 4 0 0 1 0-8 5.5 5.5 0 0 1 10.6-1.5A4 4 0 0 1 18 18"/><path d="M12 19v-6"/><path d="m9 15 3-3 3 3"/>`), (*UI).backupSection},
		{"about", "关于", "About", icon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5"/><path d="M12 8h.01"/>`), (*UI).aboutSection},
	}
	// The sections in the groups' order (settingsGroups): every one is
	// listed by a group, so none drops out of the window.
	for _, g := range settingsGroups {
		for _, id := range g.ids {
			if i := slices.IndexFunc(all, func(sec settingsSection) bool { return sec.id == id }); i >= 0 {
				settingsSections = append(settingsSections, all[i])
				all = slices.Delete(all, i, i+1)
			}
		}
	}
	settingsSections = append(settingsSections, all...) // a section a group forgot still shows, last
	settingsSections = platformSections(settingsSections, onMobile, onIOS)
}

// platformSections are secs without those the system has no use for: on a
// phone's, MCP, as no MCP server runs there (app_mcp.go), nor any agent to
// use one; on iOS, 入站 too, the core's ports and who may use them, of
// which the tunnel has none (corePorts).
func platformSections(secs []settingsSection, mobile, ios bool) []settingsSection {
	return slices.DeleteFunc(slices.Clone(secs), func(sec settingsSection) bool {
		return mobile && sec.id == "mcp" || ios && sec.id == "inbound"
	})
}

// settingsGroups order the sections and gather them under a few names, in
// the desktop's sidebar, the phone's list and the TV's: what most people
// change first, then what joins Bowel to other devices and keeps its data,
// then the core's own options, which a default suits; 关于, with what
// resets, last. The TV's 手机 (ui_tv.go) goes first where it is added.
var settingsGroups = []struct {
	zh, en string
	ids    []string
}{
	{"常用", "Common", []string{"phone", "general", "look", "tun", "inbound", "dns"}},
	{"设备与数据", "Devices & data", []string{"nearby", "devnet", "tailnet", "backup"}}, // tailnet: Android's alone (ui_tailnet.go)
	{"高级", "Advanced", []string{"core", "sniffer", "geo", "controller", "mcp"}},
	{"", "", []string{"about"}},
}

// groupSections are the sections of group g there are on this platform.
func groupSections(ids []string) []settingsSection {
	var out []settingsSection
	for _, id := range ids {
		if sec := sectionByID(id); sec.id != "" {
			out = append(out, sec)
		}
	}
	return out
}

// settingsSection is the page chosen in the sidebar, the first while none
// is. Read in a binding, it follows the choice.
func (u *UI) settingsSection() settingsSection {
	if sec := sectionByID(u.set.section.Get()); sec.id != "" {
		return sec
	}
	return settingsSections[0]
}

func coreStateWord(state string) string {
	switch state {
	case "running":
		return i18n.T("运行中", "Running")
	case "starting":
		return i18n.T("正在启动", "Starting")
	case "stopped":
		return i18n.T("未运行", "Stopped")
	case "error":
		return i18n.T("出错", "Error")
	}
	return ""
}

// sideItem is a sidebar's item. The toolkit draws every icon in the theme
// color, and the chosen row too while the sidebar has the focus; here the
// icon is painted gray in the room left for it, and the chosen row is as
// any side list's (sideRowOn), its icon in ink, focus or not. In a skin
// with a terminal's manners it is filled with the theme color, or in a box
// of brackets where the skin has those. on follows whether it is the one chosen.
func sideItem(p *pal, id string, icon *ui.SVG, label string, on func() bool) ui.Element {
	e := ui.SidebarItem(id, nil, label).Key(id).Style(style.Padding(6, 8, 6, 32))
	size, left := float32(16), float32(8)
	if onPad() { // a finger's row, its words the options' values'
		size = 20
		e.Style(style.Height(ctlTouch), style.Padding(0, 8, 0, 8+size+space2), style.FontSize(optPad.value))
		if flat(p) {
			left = 14
			e.Style(style.Height(48), style.PaddingLeft(left+size+space3), style.Radius(p.r(sideRowR(p))))
		}
	}
	col := func() style.Color {
		switch {
		case on() && p.brackets():
			return p.accentLine
		case on() && p.console:
			return p.onAccent
		case on():
			return p.ink
		}
		return p.mute
	}
	switch fill := p.ink.Alpha(.06); {
	case !p.console:
		e.Style(style.Hover(style.Background(p.hover)),
			style.When(on, style.Background(fill), style.TextColor(p.ink), style.FontWeight(500), style.Hover(style.Background(fill))))
	case p.brackets():
		e.Style(style.When(on, style.Background(style.Transparent), style.TextColor(p.accentLine)))
	default:
		e.Style(style.When(on, style.Background(p.accent), style.TextColor(p.onAccent)))
	}
	repaintOn(e, on)
	e.Draw(func(pt *ui.Painter, r ui.Rect) {
		if ui.Untrack(on) && p.brackets() {
			if p.draws("picked") {
				drawFace(pt, r, p, "picked", true, "")
			} else {
				bracketBox(pt, r, p.accentLine, false)
			}
		}
		pt.Icon(icon, ui.Rect{X: r.X + left, Y: r.Y + (r.H-size)/2, W: size, H: size}, ui.Untrack(col))
	})
	return e
}

// settingsNarrow is a window too narrow for the section list and the
// options at their full widths, as a tablet held upright (640 wide, with
// the rail): the list and the margins give the options room for two skin
// cards a row and words beside their controls. Followed in a binding.
func settingsNarrow() bool {
	w := ui.Current().Size().Get().Width
	return w > 0 && w < 720
}

// settingsSidebar lists the sections, under the window's controls (none on
// a page of the main window), with the core's version and state at its
// foot.
func (u *UI) settingsSidebar(p *pal, page bool) {
	w := float32(196)
	if flat(p) {
		w = 248 // a card, and the room before it
	}
	if p.mono() {
		w = 220 // "Developer networks" in a monospace
	}
	ground, narrow, side, end := p.paper2, float32(12), float32(10), float32(10)
	foot := float32(18)
	if flat(p) {
		ground, narrow, side, end = p.paper, 48, padGutter, 0
		foot = padGutter + sideInset + 14
	}
	remoteRegion(ui.Column(), ui.FocusRegion{Direct: true, Flow: true}).Style(style.Width(func() float32 {
		if settingsNarrow() {
			return w - narrow // a tablet held upright: the options get the room
		}
		return w
	}), style.NoShrink(true), style.Background(ground), style.BorderColor(p.hair2), ruleR(p)).Children(func() {
		if page {
			ui.Box().Style(style.Height(12), style.NoShrink(true))
		} else {
			ui.Row().Style(style.Height(titleBarHeight), style.NoShrink(true)).DragWindow()
		}
		ui.Row().Style(style.NoShrink(true), style.Padding(0, end, side, side)).Children(func() {
			box := ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center))
			if flat(p) { // the pill, whose round end the glass stands clear of
				onGround(box, p).Style(style.PaddingLeft(space2), style.PaddingRight(space2))
			}
			box.Children(func() {
				find := ui.SearchField(u.set.query).
					Placeholder(i18n.T("搜索设置", "Search settings")).Ref(&u.set.find).Key("find").
					Label(i18n.T("搜索设置", "Search settings")).
					Tooltip(i18n.T("搜索设置", "Search settings")+" "+shortcutLabel("F")).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
				if onPad() {
					find.Style(style.Height(ctlH(ctlM)), style.FontSize(ctlWordSize()), style.Radius(p.r(ctlR)), controlEdge(p))
					if !flat(p) {
						fieldState(find, p)
					}
				}
			})
		})
		// While searching no page is chosen, so a click on any goes to it
		// and ends the search.
		sel := ui.NewSignal("")
		ui.Watch(func() string {
			if u.searchingNow() {
				return ""
			}
			return u.settingsSection().id
		}, func(v, _ string) { sel.Set(v) })
		ui.Watch(sel.Get, func(v, _ string) {
			if v == "" || (v == u.set.section.Peek() && u.set.query.Peek() == "") {
				return
			}
			if u.set.query.Peek() != "" {
				u.searchJump(v, "")
			} else {
				u.set.section.Set(v)
				u.set.lit = nil
			}
		})
		ui.Sidebar(sel, func() {
			item := func(sec settingsSection) {
				b := sideItem(p, sec.id, sec.icon, sec.name(), func() bool { return sel.Get() == sec.id })
				remoteFollows(b, func() { sel.Set(sec.id) })
				if remoteUI() {
					b.OnClick(func() {
						sel.Set(sec.id)
						ui.Current().EnterFocusRegion(u.set.pane)
					})
				}
			}
			// The sections under their groups' names (settingsGroups);
			// 关于, in a group of its own, after a gap.
			for gi, g := range settingsGroups {
				secs := groupSections(g.ids)
				if len(secs) == 0 {
					continue
				}
				if flat(p) { // a card to a group, which needs no name
					padCard(ui.Column().Key(gi).Style(style.NoShrink(true), style.Gap(2), style.Padding(sideInset), style.Margin(0, 0, padGutter, 0)), p).Children(func() {
						for _, sec := range secs {
							item(sec)
						}
					})
					continue
				}
				if g.zh == "" {
					ui.Box().Key(gi).Style(style.Height(10))
					for _, sec := range secs {
						item(sec)
					}
					continue
				}
				ui.SidebarSection(i18n.T(g.zh, g.en), nil, func() {
					for _, sec := range secs {
						item(sec)
					}
				}).Key(gi)
			}
		}).Key("nav").
			Style(style.Grow(1), style.Padding(0, end, 0, side), style.Background(ground)).Label(i18n.T("设置", "Settings"))
		ui.Row().Style(style.Gap(7), style.Padding(12, 18, 16, foot), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(p.r(radiusPill)), style.NoShrink(true), style.Background(func() style.Color {
				switch u.snap.Get().Core.State {
				case "running":
					return p.good
				case "error":
					return p.signal
				case "starting":
					return p.warn
				}
				return p.faint
			}))
			ver := func() string {
				if v := u.snap.Get().Core.Version; v != "" {
					return "mihomo " + v
				}
				return "mihomo"
			}
			// MinWidth(0): a line that doesn't wrap is otherwise as wide as
			// its words, and a long version runs into the pane.
			ui.Text(ver).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).Tooltip(ver)
		})
	})
}

// ---- Search ----

// optFinder is the settings search as the results are made: the words
// typed, and the section being made, whose title goes before its first
// option that matches.
type optFinder struct {
	words []string
	sec   string
	head  func()
	jump  func(title string)
	hits  int
	// turns are what optShow showed or left out by, as the results were
	// made: one of them changing makes the results anew.
	turns []*ui.Memo[bool]
}

// optFind is the search whose results are being made; nil while a section
// is made whole. Set and read on the main thread, as the results are made
// (optScope keeps it for what they make later).
var optFind *optFinder

func searchWords(q string) []string { return strings.Fields(strings.ToLower(q)) }

// searching tells whether search results are being made, which leave out
// what isn't an option: a section's note, its headings, its other parts.
func searching() bool { return optFind != nil }

// optMatch tells whether an option, by its name and what it does, is
// made: always, outside a search; in one, when each word typed is in them
// or in its section's name. The first in a section makes its title.
func optMatch(texts ...string) bool {
	f := optFind
	if f == nil {
		return true
	}
	hay := strings.ToLower(f.sec + "\n" + strings.Join(texts, "\n"))
	for _, w := range f.words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	if h := f.head; h != nil {
		f.head = nil
		h()
	}
	f.hits++
	return true
}

// searchResults makes every section's options that match words, under
// their sections' titles.
//
// A section's title is made by its first option that matches, and the
// word that nothing matches by there being none: both are known only as
// the options are made, one after another. So an option shown only while
// another holds (optShow) is here made or left out as that holds now, and
// all the results are made anew when it turns: made later, on its own, it
// had the last section's title and name, or none.
func (u *UI) searchResults(p *pal, words []string) {
	phone := ui.Untrack(onPhone)
	ui.Dynamic(func() {
		f := &optFinder{words: words}
		s := ui.Untrack(u.shownSettings)
		optFind = f
		defer func() { optFind = nil }()
		for _, sec := range settingsSections {
			f.sec, f.head = sec.name(), func() { u.searchHead(p, sec) }
			f.jump = func(title string) { u.searchJump(sec.id, title) }
			if phone { // a phone has no sidebar: the section is a page pushed
				f.jump = func(title string) {
					u.searchJump(sec.id, title)
					u.phoneShowSection(sec.id)
				}
			}
			ui.Column().Key(sec.id).Children(func() { sec.body(u, p, s) })
		}
		if f.hits == 0 {
			ui.Text(i18n.T("没有相符的设置", "No settings match")).Style(style.FontSize(textBody), style.TextColor(p.mute), style.Padding(48, 0), style.AlignSelf(style.Center))
		}
		for _, m := range f.turns { // followed here, not where the options are made
			m.Get()
		}
	})
}

// searchHead is a section's title among the search results; a click opens
// the section and ends the search.
func (u *UI) searchHead(p *pal, sec settingsSection) {
	ui.Row().Style(style.Padding(16, 0, 0, 0)).Children(func() {
		b := ui.ButtonBase().Key("head").Group().Style(style.Padding(3, 7, 3, 5), style.Radius(p.r(radiusInner))).Label(sec.name()).
			Tooltip(i18n.T("打开这一页", "Open this page"))
		word := style.Of(style.TextColor(p.mute))
		b.OnClick(func() {
			u.searchJump(sec.id, "")
			if ui.Untrack(onPhone) {
				u.phoneShowSection(sec.id)
			}
		}).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Icon(sec.icon).Style(style.Width(13), style.Height(13), word)
				ui.Text(sec.name()).Style(style.FontSize(textMeta), style.FontWeight(600), word)
			})
		})
	})
}

// optLight is what a jump from the search lights up on the section it
// opens: the one option it named, or else every option the search's words
// match there. Its titles flash, and the page scrolls to the first.
type optLight struct {
	sec    string
	words  []string
	title  string
	at     time.Time
	scroll bool // still to scroll to the first
}

// optLit is the light of the section being made, nil when none; as
// optFind, set and read on the main thread as the section is made.
var optLit *optLight

// litFor is how long a jump's flash lasts.
const litFor = 1900 * time.Millisecond

// litFrames is the flash: on, a blink, on, and fading.
var litFrames = []ui.Keyframe{
	{At: 0, Value: 0},
	{At: 120 * time.Millisecond, Value: 1, Ease: ui.EaseOut},
	{At: 420 * time.Millisecond, Value: 1},
	{At: 600 * time.Millisecond, Value: .15, Ease: ui.EaseInOut},
	{At: 780 * time.Millisecond, Value: 1, Ease: ui.EaseInOut},
	{At: 1200 * time.Millisecond, Value: 1},
	{At: litFor, Value: 0, Ease: ui.EaseInOut},
}

// searchJump ends the search on section sec, lighting the option titled
// title there, or with none every option the search matched in it. In a
// handler.
func (u *UI) searchJump(sec, title string) {
	u.set.lit = &optLight{sec: sec, words: searchWords(u.set.query.Peek()), title: title, at: time.Now(), scroll: true}
	u.set.section.Set(sec)
	u.set.query.Set("")
}

// lighting is the light for section sec as it is made: the last jump's,
// once, while it is new.
func (s *settingsUI) lighting(sec string) *optLight {
	l := s.lit
	s.lit = nil
	if l == nil || l.sec != sec || time.Since(l.at) > litFor+100*time.Millisecond {
		return nil
	}
	if lightTrace != nil {
		lightTrace(l)
	}
	return l
}

// lightTrace, if set, sees the light a section is made with.
var lightTrace func(l *optLight)

// lights tells whether an option, by its title and what it does, is lit.
// Without a title named, a word may be in the section's name, as in the
// search, but one at least must be in the option's own words.
func (l *optLight) lights(texts []string) bool {
	if l.title != "" {
		return len(texts) > 0 && texts[0] == l.title
	}
	hay := strings.ToLower(strings.Join(texts, "\n"))
	own := false
	for _, w := range l.words {
		if strings.Contains(hay, w) {
			own = true
		} else if sec := sectionByID(l.sec); !strings.Contains(strings.ToLower(sec.name()), w) {
			return false
		}
	}
	return own
}

func sectionByID(id string) settingsSection {
	for _, sec := range settingsSections {
		if sec.id == id {
			return sec
		}
	}
	return settingsSection{}
}

// optFlash lights an option's title, e, when the jump that opened its page
// lit it: its title, and texts after, the rest of what it says. The first
// lit comes into view. The flash fades to gray while the window is not
// active, as AppKit fades an inactive window's selection.
func optFlash(e ui.Element, p *pal, texts ...string) ui.Element {
	l := optLit
	if l == nil || !l.lights(texts) {
		return e
	}
	a := ui.Keyframes(litFrames, ui.KeyframeOptions{NonMotion: true})
	col := func() style.Color {
		if !p.drawnActive() {
			return p.mute.Alpha(.22 * a.Get())
		}
		return p.accent.Alpha(.3 * a.Get())
	}
	e.Style(style.Background(col), style.Shadow(func() style.BoxShadow { return style.BoxShadow{Spread: 4, Color: col()} }), style.Radius(p.r(radiusTag)))
	if l.scroll {
		l.scroll = false
		c := ui.Current()
		c.After(0, func() { e.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center, Animation: &ui.Smooth}) })
	}
	return e
}

// optScope is what the options being made are made for: a search, a lit
// jump, a TV's rows or its panel. optShow makes what it shows later in the
// same.
type optScope struct {
	find        *optFinder
	lit         *optLight
	tv, tvField bool
	tvUI        *UI
}

func optNow() optScope { return optScope{optFind, optLit, optTV, optTVField, optTVUI} }

// in runs fn with o as what the options are made for.
func (o optScope) in(fn func()) {
	was := optNow()
	optFind, optLit, optTV, optTVField, optTVUI = o.find, o.lit, o.tv, o.tvField, o.tvUI
	defer func() { optFind, optLit, optTV, optTVField, optTVUI = was.find, was.lit, was.tv, was.tvField, was.tvUI }()
	fn()
}

// optShow is ui.Show for options: what then makes, while cond holds, is
// made for what the options around it are (optScope). Among a search's
// results it is made now or not at all, and the results are made anew when
// cond turns (searchResults).
func optShow[V bool | func() bool](cond V, then func()) {
	o := optNow()
	if f := o.find; f != nil {
		on, _ := any(cond).(bool)
		if fn, ok := any(cond).(func() bool); ok {
			m := ui.NewMemo(fn)
			f.turns = append(f.turns, m)
			on = ui.Untrack(m.Get)
		}
		if on {
			then()
		}
		return
	}
	ui.Show(cond, func() { o.in(then) })
}

// sectionNote is the line under a section's title saying what it is about,
// a value or a binding.
func sectionNote[S string | func() string](p *pal, s S) {
	if searching() {
		return
	}
	sc := optSc()
	if optTV { // the TV's options are cards: no rule between them and this
		ui.Text(strOf(s)).Style(style.FontSize(sc.desc), style.TextColor(p.mute), style.Padding(0, 2, sc.padY, 2))
		return
	}
	if onPad() { // over the cards, in line with their words
		ui.Text(strOf(s)).Style(style.FontSize(sc.desc), style.LineHeight(leadText), style.TextColor(p.mute), style.Padding(0, optCardX, space3, optCardX))
		return
	}
	ui.Text(strOf(s)).Style(style.FontSize(sc.desc), style.TextColor(p.mute), style.Padding(0, 0, sc.padY/2+1, 0), style.BorderColor(p.hair), ruleB(p))
}

// androidRows is onAndroid as the settings' rows go by it, for those only
// Android has (the VPN's notification); a test sets it to see Android's
// rows.
var androidRows = onAndroid

// mobileRows is onMobile as the settings' rows go by it; a test sets it.
var mobileRows = onMobile

func (u *UI) generalSection(p *pal, _ settings.Settings) {
	note := i18n.T("Bowel 自己的偏好：语言、启动和快捷键", "Bowel's own preferences: language, startup and shortcuts")
	switch {
	case androidRows:
		note = i18n.T("Bowel 自己的偏好：语言和通知", "Bowel's own preferences: language and the notification")
	case mobileRows:
		note = i18n.T("Bowel 自己的偏好：语言", "Bowel's own preferences: the language")
	}
	sectionNote(p, note)
	optGroup(p, "", func() {
		optRow(p, i18n.T("语言", "Language"), i18n.T("界面使用的语言", "The language of the interface"), func() {
			names := make([]string, len(i18n.Languages))
			for i, l := range i18n.Languages {
				names[i] = i18n.Names[l]
			}
			u.optSegment(p, "lang", i18n.T("语言", "Language"), names, func() int {
				return max(0, slices.Index(i18n.Languages, u.shownSettings().Language))
			}, func(i int) {
				l := i18n.Languages[i]
				i18n.Set(l) // at once; the app saves it after
				u.setOpt(func(s *settings.Settings) { s.Language = l })
			})
		})
	})
	// A phone's system has no open at login nor global shortcut (mygo:
	// unsupported). What a restart brings back on Android is the VPN, with
	// no window (BootReceiver): 开机后恢复 VPN in the VPN's section
	// (ui_vpn_android.go), so 静默启动 has nothing to hide; on iOS the
	// system's VPN settings (断线后自动接管).
	if !mobileRows {
		optGroup(p, i18n.T("启动", "Startup"), func() {
			loginDesc := func() string {
				if s := u.snap.Get(); s.LoginNeedsAdmin && s.OpenAtLogin {
					return loginAdminNote()
				}
				return loginLabel(runtime.GOOS)
			}
			openAtLogin := func() bool { return u.snap.Get().OpenAtLogin }
			u.optToggle(p, "login", i18n.T("开机启动", "Open at login"), loginDesc, openAtLogin, nil, func(on bool) {
				u.editSnap(func(s *Snapshot) { s.OpenAtLogin = on }) // shown at once; the next snapshot says what the system did
				if u.app != nil {
					go func() {
						if err := u.app.setOpenAtLogin(on); err != nil {
							u.settingsToast(err.Error())
							u.app.refresh()
						}
					}()
				}
			})
			// 静默启动 is only for an open at login (app.go): shown under it.
			optSub(p, func() bool { return openAtLogin() || u.shownSettings().StartHidden }, func() {
				u.optSwitch(p, "hidden", i18n.T("静默启动", "Start hidden"), startHiddenDesc(), func() bool { return u.shownSettings().StartHidden },
					func(s *settings.Settings, on bool) { s.StartHidden = on })
			})
			u.hotkeyOption(p)
		})
	}

	if !mobileRows { // a phone's links are declared as it is built, clash:// not among them
		optGroup(p, i18n.T("链接", "Links"), func() {
			v := func() ClashLinksView { return u.snap.Get().ClashLinks }
			u.optToggle(p, "clash-links", i18n.T("用 Bowel 打开 clash:// 链接", "Open clash:// links with Bowel"), func() string { return clashLinkDesc(v()) },
				func() bool { return v().On() }, func() bool { return !v().Can }, func(on bool) {
					if u.app == nil {
						return
					}
					u.editSnap(func(s *Snapshot) { s.ClashLinks.Asked, s.ClashLinks.Ours = on, on }) // shown at once; the next snapshot says what the system did
					go func() {
						if err := u.app.setClashLinks(on); err != nil {
							u.settingsToast(err.Error())
						}
					}()
				})
		})
	}

	if mobileRows && !androidRows {
		return // iOS: no menu bar, and the VPN has no notification to show the rates in
	}
	optGroup(p, trayHeading(runtime.GOOS), func() {
		title, desc := traySpeedLabel(runtime.GOOS)
		if androidRows {
			// The VPN's notification has always shown the rates: on unless
			// turned off, where the menu bar's are off unless asked for.
			u.optSwitch(p, "trayspeed", title, desc, func() bool { return !u.shownSettings().NoNotifySpeed },
				func(s *settings.Settings, on bool) { s.NoNotifySpeed = !on })
			return
		}
		u.optSwitch(p, "trayspeed", title, desc, func() bool { return u.shownSettings().TraySpeed },
			func(s *settings.Settings, on bool) { s.TraySpeed = on })
		// Only the menu bar stacks them: the Windows tray tells them in a
		// tooltip, and a Linux indicator's label is one line.
		if traySpeedStacks(runtime.GOOS) {
			optSub(p, func() bool { return u.shownSettings().TraySpeed }, func() {
				title, desc := traySpeedTwoLinesLabel()
				u.optSwitch(p, "trayspeed2", title, desc, func() bool { return u.shownSettings().TraySpeedTwoLines },
					func(s *settings.Settings, on bool) { s.TraySpeedTwoLines = on })
			})
		}
		title, desc = lightweightLabel()
		u.optSwitch(p, "lightweight", title, desc, func() bool { return u.shownSettings().Lightweight },
			func(s *settings.Settings, on bool) { s.Lightweight = on })
	})
}

// trayHeading names the group of the options for the menu bar's icon, as
// the system goos calls the place.
func trayHeading(goos string) string {
	switch goos {
	case "windows", "linux":
		return i18n.T("托盘", "Tray")
	case "android":
		return i18n.T("通知", "Notification")
	}
	return i18n.T("菜单栏", "Menu bar")
}

// lookSection is 外观: the short rows first, light or dark, the theme
// color, the board's borders and the skin's motion, so that a remote or a
// thumb reaches them at once; then the skins, a large grid, and the skins
// to install under them. The skin and the theme color are s's: picking
// another makes the window anew.
func (u *UI) lookSection(p *pal, s settings.Settings) {
	// A tablet's title says as much.
	if !onPad() {
		sectionNote(p, i18n.T("皮肤、深浅色和主题色", "The skin, light or dark, and the theme color"))
	}
	optGroup(p, "", func() {
		optRow(p, i18n.T("深浅色", "Light and dark"), phoneSays(i18n.T("浅色、深色，或跟随 Mac 的设置", "Light, dark, or as the Mac is set")), func() {
			if f := skinByID(s.Skin).fixed(); f != "" {
				word := i18n.T("这款皮肤只有深色", "This skin is dark only")
				if f == "light" {
					word = i18n.T("这款皮肤只有浅色", "This skin is light only")
				}
				ui.Text(word).Style(style.FontSize(optSc().value), style.TextColor(p.mute))
				return
			}
			names := []string{i18n.T("跟随系统", "System"), i18n.T("浅色", "Light"), i18n.T("深色", "Dark")}
			u.optSegment(p, "appearance", i18n.T("深浅色", "Light and dark"), names, func() int {
				return max(0, slices.Index(settings.Appearances, u.shownSettings().Appearance))
			}, func(i int) {
				a := settings.Appearances[i]
				u.setOpt(func(s *settings.Settings) { s.Appearance = a })
			})
		})
		if optTV || !onMobile && !ui.Untrack(onPhone) {
			title := i18n.T("字号", "Text size")
			optRow(p, title, "", func() {
				u.optSegment(p, "largeText", title, textSizes(), u.textSize, u.setTextSize)
			})
		}
		optRow(p, i18n.T("主题色", "Theme color"), i18n.T("按钮、开关和选中项的颜色", "The color of buttons, switches and what is selected"), func() {
			gap := float32(4)
			if ui.Untrack(onPhone) {
				gap = 0 // the presses are wide enough apart
			}
			ui.Row().Style(style.Gap(gap), style.Align(style.Center)).Children(func() {
				for _, a := range accentPresets {
					u.accentSwatch(p, a.hex, i18n.T(a.zh, a.en), strings.EqualFold(s.Accent, a.hex))
				}
			})
			custom := func() string {
				if a := u.shownSettings().Accent; a != "ink" {
					return a
				}
				return ""
			}
			u.optText(p, "accent", i18n.T("主题色", "Theme color"), custom, 86, func(v string) {
				v = strings.ToUpper(strings.TrimSpace(v))
				if v != "" && v[0] != '#' {
					v = "#" + v
				}
				if v == "" {
					v = "ink"
				}
				if !settings.ValidAccent(v) {
					u.setToast(i18n.T("主题色要写成 #RRGGBB", "The theme color must be #RRGGBB"))
					return
				}
				u.setOpt(func(s *settings.Settings) { s.Accent = v })
			}, fieldOpts{placeholder: "#RRGGBB"}).Style(style.Margin(0, 0, 0, 6))
		})
		optRow(p, i18n.T("边框", "Borders"), i18n.T("首页各块之间的线：笔直，或像 logo 一样弯曲", "The lines between the home board's blocks: straight, or bending like the logo's"), func() {
			names := []string{i18n.T("笔直", "Straight"), i18n.T("弯曲", "Twisted")}
			u.optSegment(p, "borders", i18n.T("边框", "Borders"), names, func() int {
				return max(0, slices.Index(settings.BorderStyles, u.shownSettings().Borders))
			}, func(i int) {
				b := settings.BorderStyles[i]
				u.setOpt(func(s *settings.Settings) { s.Borders = b })
			})
		})
		u.optSwitch(p, "skinmotion", i18n.T("皮肤动效", "Skin motion"),
			i18n.T("飘雪、闪烁的彩灯这类会动的装饰；关掉后静止不动，不再占用 CPU", "Decorations that move, as falling snow and twinkling lights; off, they hold still and use no CPU"),
			func() bool { return !u.shownSettings().SkinStill }, func(s *settings.Settings, on bool) { s.SkinStill = !on })
	})
	optGroup(p, "", func() {
		optWide(p, i18n.T("皮肤", "Skin"), i18n.T("整个界面的颜色、字体、圆角与质感；主题色随之换成皮肤自己的", "The whole interface's colors, type, corners and texture; the theme color changes to the skin's own"), func() {
			// As many columns as cards skinCardW wide fit the grid's width,
			// which they share: no column of empty room at the right on a
			// wide window, two on a tablet held upright.
			grid := ui.Box().Key("skins")
			gw := grid.Size()
			grid.Style(style.Gap(10), style.Grow(1), style.MinWidth(0), style.Columns(func() style.TrackList {
				return style.Repeat(skinColsFor(gw.Get().Width), style.Fr(1))
			}))
			in := skinByID(s.Skin).id
			grid.Children(func() {
				for i := range skins {
					u.skinCard(p, &skins[i], in == skins[i].id)
				}
			})
		})
		u.skinGallerySection(p, s) // the skins to install, under the built-in ones (ui_skin_gallery.go)
	})
}

// skinColsFor is how many skin cards a row of a grid w wide holds: 3 until
// its width is known.
func skinColsFor(w float32) int {
	if w <= 0 {
		return 3
	}
	return max(1, int((w+10)/(skinCardW+10)))
}

// traySpeedTwoLinesLabel names the option that puts the menu bar's rates on
// two lines.
func traySpeedTwoLinesLabel() (title, desc string) {
	return i18n.T("网速分两行显示", "Show the speed on two lines"),
		i18n.T("上传在上、下载在下，在菜单栏里占的宽度更窄", "Upload on top and download below, which takes less room in the menu bar")
}

// lightweightLabel names the option that lets the interface go with its
// window (app_lightweight.go).
func lightweightLabel() (title, desc string) {
	return i18n.T("轻量模式", "Lightweight mode"),
		i18n.T("关闭窗口后释放界面占用的内存，代理照常运行；再打开时重新载入界面", "Closing the window frees the memory the interface uses while the proxy keeps running; opening it loads the interface again")
}

// loginLabel is what 开机启动 does, in the words of the system.
func loginLabel(goos string) string {
	switch goos {
	case "windows":
		return i18n.T("登录 Windows 时自动打开 Bowel", "Open Bowel when you sign in to Windows")
	case "linux":
		return i18n.T("登录桌面时自动打开 Bowel", "Open Bowel when you log in to the desktop")
	}
	return i18n.T("登录 Mac 时自动打开 Bowel", "Open Bowel when you log in to this Mac")
}

// loginAdminNote is said in place of loginLabel when Windows won't start
// bowel at login because the program is marked to run as administrator.
func loginAdminNote() string {
	return i18n.T("bowel.exe 设成了以管理员身份运行，Windows 登录时会跳过它。在 bowel.exe 的属性 › 兼容性中取消勾选「以管理员身份运行此程序」，「更改所有用户的设置」里也要取消",
		"bowel.exe is set to run as administrator, so Windows skips it at sign-in. In bowel.exe’s Properties › Compatibility, clear “Run this program as an administrator”, under “Change settings for all users” too")
}

// traySpeedLabel names the option that puts the rates by the menu bar icon,
// as the system goos shows them (trayText).
func traySpeedLabel(goos string) (title, desc string) {
	switch goos {
	case "windows":
		return i18n.T("在托盘图标上显示网速", "Show network speed on the tray icon"),
			i18n.T("接管时，鼠标停在托盘图标上会显示实时的下载和上传速度", "While taken over, hovering the tray icon shows the live download and upload rates")
	case "linux":
		return i18n.T("在托盘图标旁显示网速", "Show network speed beside the tray icon"),
			i18n.T("接管时，实时的下载和上传速度显示在图标旁边；有些桌面的面板不显示这段文字", "While taken over, the live download and upload rates stand beside the icon; some desktops’ panels don’t show this text")
	case "android":
		return i18n.T("在通知栏显示网速", "Show network speed in the notification"),
			i18n.T("接管时，实时的下载和上传速度显示在 VPN 的通知里", "While taken over, the live download and upload rates show in the VPN's notification")
	}
	return i18n.T("在菜单栏显示网速", "Show network speed in the menu bar"),
		i18n.T("接管时，实时的下载和上传速度显示在图标旁边", "While taken over, the live download and upload rates stand beside the icon")
}

// skinCardW is a skin card's narrowest width, its ring included; the
// cards share what is left of a row.
const skinCardW = 157

// skinCard is one skin to pick: a small board in its own colors, faces,
// corners and texture, as the Mac's appearance draws it, with its name
// under it; ringed when it is the one in use (on).
func (u *UI) skinCard(p *pal, k *skin, on bool) {
	sp := *k.pal(p.dark)
	sp.setAccent(k.accent)
	b := ui.ButtonBase().Key("skin-"+k.id).Style(style.Direction(style.Vertical), style.MinWidth(0), style.Gap(7), style.Padding(4), style.Radius(p.r(radiusPanel)), style.BorderWidth(1.5), style.BorderColor(style.Transparent)).
		Label(k.name()).Tooltip(k.note())
	switch {
	case on && p.brackets():
		picked(b, p, on)
	case on:
		b.Style(style.BorderColor(p.ink))
	}
	b.OnClick(func() {
		if !on {
			u.setOpt(func(s *settings.Settings) { skinPick(s, k.id) })
		}
	}).Children(func() {
		ui.Box().FocusAsIs().Style(style.AlignSelf(style.Stretch), style.Height(92), style.Radius(max(sp.r(radiusBox), radiusMark)), style.Background(sp.paper), style.BorderWidth(1), style.BorderColor(p.hair), style.Overflow(style.Clip)).Children(func() {
			ui.Column().Style(style.Padding(9, 10), style.Gap(5)).Children(func() {
				ui.Row().Style(style.Gap(3)).Children(func() {
					lit(ui.Box().Style(style.Width(26), style.Height(8), style.Radius(sp.r(radiusTag)), style.Background(sp.accent)), &sp)
					ui.Box().Style(style.Width(18), style.Height(8), style.Radius(sp.r(radiusTag)), style.Background(sp.hair))
					ui.Box().Style(style.Width(18), style.Height(8), style.Radius(sp.r(radiusTag)), style.Background(sp.hair))
				})
				disp(ui.Text(i18n.T("香港 03", "Tokyo 03")), &sp).Style(style.FontSize(textSection), style.FontWeight(600), style.TextColor(sp.ink), style.NoWrap(true))
				// Draw the 18 preview bars in one painter call instead of 18
				// layout boxes per skin card (300+ fewer layout nodes when
				// pushing 外观 on mobile).
				var bars [18]struct {
					h   float32
					col style.Color
				}
				for i := 0; i < 18; i++ {
					id := []string{"media", "default", "ai", "dev", "media", "default"}[i%6]
					bars[i].h = 5 + 13*hash(i+len(k.id))
					bars[i].col = sp.routeColor(id)
				}
				ui.Box().Style(style.Height(18), style.AlignSelf(style.Stretch)).Draw(func(pt *ui.Painter, r ui.Rect) {
					for i, b := range bars {
						x := r.X + float32(i)*7
						if x+5 > r.X+r.W {
							break
						}
						pt.Fill(ui.Rect{X: x, Y: r.Y + r.H - b.h, W: 5, H: b.h}, b.col, 0)
					}
				})
			})
			if sp.pack.Surface("card") != nil {
				place := pickPlace + k.id
				ui.Box().Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).IgnoreInput(true).Draw(func(pt *ui.Painter, r ui.Rect) { cardSurface(pt, r, &sp, place) })
			}
		})
		ui.Row().Style(style.Gap(6), style.Padding(0, 2, 2, 2), style.Align(style.Center)).Children(func() {
			ui.Text(k.name()).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
			if k.fixed() == "dark" {
				ui.Text(i18n.T("深色", "Dark")).Style(style.FontSize(textLabel), style.TextColor(p.mute))
			}
		})
	})
}

// accentSwatch is one theme color to pick: a dot of it, ringed when it
// is the one in use (on).
func (u *UI) accentSwatch(p *pal, hex, name string, on bool) {
	col := p.ink
	if hex != "ink" {
		col = style.Hex(accentHex(hex, p.dark))
	}
	ring := style.Transparent
	if on {
		ring = p.ink
	}
	// On a phone a finger presses it: the press takes phoneTap and the
	// dot is 26 across in the middle, its ring around it.
	hit, dot := float32(26), float32(17)
	if ui.Untrack(onPhone) {
		hit, dot = phoneTap, 26
	} else if onPad() {
		hit, dot = 38, 24
	}
	box := dot + 2*3 + 2*1.5
	ui.ButtonBase().Key("accent-"+hex).Style(style.Width(hit), style.Height(hit), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center)).
		Label(name).Tooltip(name).OnClick(func() {
		u.setOpt(func(s *settings.Settings) { s.Accent = hex })
	}).Children(func() {
		ui.Box().Style(style.Width(box), style.Height(box), style.NoShrink(true), style.Radius(p.r(box/2)), style.Padding(3), style.BorderWidth(1.5), style.BorderColor(ring)).Children(func() {
			d := ui.Box().Style(style.Width(dot), style.Height(dot), style.Radius(p.r(dot/2)), style.Background(col), style.BorderWidth(1), style.BorderColor(p.hair))
			if hex != "ink" { // ink on the focus's plate of ink would not show
				d.FocusAsIs()
			}
		})
	})
}

func (u *UI) inboundSection(p *pal, _ settings.Settings) {
	sectionNote(p, i18n.T("流量从哪里进到 mihomo", "Where traffic enters mihomo"))
	optGroup(p, "", func() {
		optRow(p, i18n.T("混合端口", "Mixed port"), i18n.T("HTTP 和 SOCKS5 共用一个端口，系统代理指向它", "One port for both HTTP and SOCKS5; the system proxy points at it"), func() {
			u.optNumber(p, "port", i18n.T("混合端口", "Mixed port"), func() int { return u.shownSettings().MixedPort }, "", func(v int) {
				u.setOpt(func(s *settings.Settings) { s.MixedPort = v })
			})
		})
		optRow(p, i18n.T("HTTP 端口", "HTTP port"), i18n.T("只收 HTTP 代理的端口，0 不开", "A port for HTTP proxying only; 0 is off"), func() {
			u.optNumber(p, "http", i18n.T("HTTP 端口", "HTTP port"), func() int { return u.shownSettings().HTTPPort }, "", func(v int) {
				u.setOpt(func(s *settings.Settings) { s.HTTPPort = v })
			})
		})
		optRow(p, i18n.T("SOCKS 端口", "SOCKS port"), i18n.T("只收 SOCKS5 的端口，0 不开", "A port for SOCKS5 only; 0 is off"), func() {
			u.optNumber(p, "socks", i18n.T("SOCKS 端口", "SOCKS port"), func() int { return u.shownSettings().SocksPort }, "", func(v int) {
				u.setOpt(func(s *settings.Settings) { s.SocksPort = v })
			})
		})
	})
	optGroup(p, i18n.T("局域网", "LAN"), func() {
		if gatewaySupported() {
			optRow(p, i18n.T("网关模式", "Gateway mode"), gatewayDesc(), func() {
				onLine(ui.Row(), p).Children(func() { u.gatewaySwitch(p, "gateway", u.setToast) })
			})
			if !searching() {
				optShow(u.gatewayShownOn, func() {
					ui.Column().Style(style.Padding(10, 0, 12, 0), style.BorderColor(p.hair2), ruleB(p)).Children(func() { u.gatewayGuide(p, u.setToast) })
				})
			}
		}
		lan := func() string {
			s, snap := u.shownSettings(), u.snap.Get()
			if s.AllowLan && onAndroid && len(usersOf(s.Authentication)) == 0 {
				// A phone shares only with a login (droidlock.go): say so, not "on".
				return i18n.T("没有认证：手机不会共享给局域网。在下面的「认证」里加一个用户名:密码", "No login: the phone doesn't share with the LAN. Add a user:password under Authentication below")
			}
			if !s.AllowLan || snap.Takeover.LanAddr == "" {
				return i18n.T("同一网络里的设备可以把 Bowel 当代理用", "Devices on the same network can use Bowel as their proxy")
			}
			said := i18n.T("其他设备连 ", "Other devices connect to ") + snap.Takeover.LanAddr
			if user, pass, ok := lanLoginOf(s); ok && onAndroid {
				said += fmt.Sprintf(i18n.T("，用户名 %s，密码 %s", ", user %s, password %s"), user, pass)
			}
			return said
		}
		allowLan := func() bool { return u.shownSettings().AllowLan }
		u.optToggle(p, "lan", i18n.T("允许局域网连接", "Allow LAN connections"), lan, allowLan, nil, func(on bool) {
			u.setOpt(func(s *settings.Settings) {
				s.AllowLan = on
				if on && onAndroid {
					lanLogin(s) // as setLan: a phone's shared port is never open to anyone
				}
			})
		})
		// Who may connect, and how they sign in: only while the LAN may.
		optSub(p, allowLan, func() {
			optWide(p, i18n.T("允许的地址", "Allowed addresses"), i18n.T("只有这些网段的设备能连，如 192.168.0.0/16", "Only devices in these networks may connect, as 192.168.0.0/16"), func() {
				u.optList(p, "lanips", i18n.T("允许的地址", "Allowed addresses"), func() []string { return u.shownSettings().LanAllowedIPs }, func(v []string) {
					u.setOpt(func(s *settings.Settings) { s.LanAllowedIPs = v })
				})
			})
			optWide(p, i18n.T("认证", "Authentication"), i18n.T("用户名:密码；局域网设备要先登录，本机不用", "user:password; LAN devices sign in first, this Mac never does"), func() {
				u.optList(p, "auth", i18n.T("认证", "Authentication"), func() []string { return u.shownSettings().Authentication }, func(v []string) {
					u.setOpt(func(s *settings.Settings) { s.Authentication = v })
				})
			})
		})
	})
	optGroup(p, i18n.T("系统代理", "System proxy"), func() {
		optWide(p, i18n.T("不走代理", "Bypass"), i18n.T("系统代理跳过这些域名和网段", "Domains and networks the system proxy skips"), func() {
			u.optList(p, "bypass", i18n.T("不走代理", "Bypass"), func() []string { return u.shownSettings().Bypass }, func(v []string) {
				u.setOpt(func(s *settings.Settings) { s.Bypass = v })
			})
		})
		u.uwpRow(p)
	})
}

// ipv6Note says what the IPv6 setting does, and what Auto is doing now.
func ipv6Note(mode core.IPv6Mode, st devnet.IPv6State) string {
	switch {
	case mode == core.IPv6Off:
		return i18n.T("只用 IPv4", "IPv4 only")
	case mode == core.IPv6On:
		return i18n.T("总是解析和连接 IPv6 地址，当前网络没有 IPv6 时可能连不上", "Always resolve and connect to IPv6 addresses. Sites may fail on a network without IPv6")
	case st.Usable:
		return fmt.Sprintf(i18n.T("现在已启用：%s 上的 IPv6 可用", "On now: IPv6 works on %s"), st.Iface)
	case st.Reason == devnet.IPv6NoAddress:
		return i18n.T("现在已停用：当前网络没有公网 IPv6 地址", "Off now: this network has no public IPv6 address")
	case st.Reason == devnet.IPv6Unreachable:
		return i18n.T("现在已停用：当前网络的 IPv6 连不通", "Off now: IPv6 doesn't reach the internet on this network")
	}
	return i18n.T("只在当前网络真正有 IPv6 时启用", "On only while the current network really has IPv6")
}

func (u *UI) coreSection(p *pal, _ settings.Settings) {
	u.coreManagerSection(p)
	sectionNote(p, i18n.T("mihomo 自己的行为", "How mihomo itself behaves"))
	optGroup(p, "", func() {
		optRow(p, i18n.T("日志级别", "Log level"), i18n.T("「活动 · 日志」里内核日志的详细程度", "How detailed the core's log under Activity · Log is"), func() {
			// Five levels: a menu, not a row of segments.
			u.optSelect(p, "log", i18n.T("日志级别", "Log level"), settings.LogLevels, settings.LogLevels, func() string { return u.shownSettings().LogLevel }, func(v string) {
				u.setOpt(func(s *settings.Settings) { s.LogLevel = v })
			})
		})
		optRow(p, "IPv6", func() string { return ipv6Note(u.shownSettings().IPv6, u.snap.Get().Dev.Env.IPv6) }, func() {
			labels := []string{i18n.T("关闭", "Off"), i18n.T("自动", "Auto"), i18n.T("开启", "On")}
			u.optSegment(p, "ipv6", "IPv6", labels, func() int {
				return max(0, slices.Index(core.IPv6Modes, string(u.shownSettings().IPv6)))
			}, func(i int) {
				u.setOpt(func(s *settings.Settings) { s.IPv6 = core.IPv6Mode(core.IPv6Modes[i]) })
			})
		})
		u.optSwitch(p, "unified", i18n.T("统一延迟", "Unified delay"), i18n.T("测速时扣掉握手，不同协议的延迟可以直接比较", "Leave out the handshake when testing, so delays of different protocols compare"),
			func() bool { return u.shownSettings().UnifiedDelay }, func(s *settings.Settings, on bool) { s.UnifiedDelay = on })
		u.optSwitch(p, "tcpc", i18n.T("TCP 并发", "TCP concurrent"), i18n.T("一个域名有多个 IP 时同时连，用最先连上的", "When a domain has several IPs, dial them all and use the first to connect"),
			func() bool { return u.shownSettings().TCPConcurrent }, func(s *settings.Settings, on bool) { s.TCPConcurrent = on })
		optRow(p, i18n.T("进程匹配", "Process matching"), i18n.T("找出连接来自哪个 App；strict 只在规则用到时找", "Find the app behind a connection; strict only when a rule needs it"), func() {
			u.optChoice(p, "findproc", i18n.T("进程匹配", "Process matching"), core.FindProcess, func() string { return u.shownSettings().FindProcess }, func(v string) {
				u.setOpt(func(s *settings.Settings) { s.FindProcess = v })
			})
		})
		optRow(p, i18n.T("TLS 指纹", "TLS fingerprint"), i18n.T("所有节点的 TLS 握手模仿的浏览器", "The browser every node's TLS handshake imitates"), func() {
			labels := make([]string, len(core.Fingerprints))
			for i, f := range core.Fingerprints {
				labels[i] = f
				if f == "" {
					labels[i] = i18n.T("不模仿", "None")
				}
			}
			u.optSelect(p, "fp", i18n.T("TLS 指纹", "TLS fingerprint"), core.Fingerprints, labels, func() string { return u.shownSettings().Fingerprint }, func(v string) {
				u.setOpt(func(s *settings.Settings) { s.Fingerprint = v })
			})
		})
		optRow(p, i18n.T("出站网卡", "Outbound interface"), i18n.T("流量从哪块网卡出去，如 en0；留空自动", "The interface traffic leaves by, as en0; empty picks it"), func() {
			u.optText(p, "iface", i18n.T("出站网卡", "Outbound interface"), func() string { return u.shownSettings().Interface }, 120, func(v string) {
				v = strings.TrimSpace(v)
				u.setOpt(func(s *settings.Settings) { s.Interface = v })
			}, fieldOpts{placeholder: i18n.T("自动", "Automatic")})
		})
	})
	optGroup(p, i18n.T("连接保活", "Keep-alive"), func() {
		optRow(p, i18n.T("保活间隔", "Keep-alive interval"), i18n.T("TCP keep-alive 探测的间隔", "How often TCP keep-alive probes"), func() {
			u.optNumber(p, "keepalive", i18n.T("保活间隔", "Keep-alive interval"), func() int { return u.shownSettings().KeepAliveInterval }, i18n.T("秒", "s"), func(v int) {
				u.setOpt(func(s *settings.Settings) { s.KeepAliveInterval = v })
			})
		})
		u.optSwitch(p, "nokeepalive", i18n.T("关闭保活", "Disable keep-alive"), i18n.T("省电，但空闲连接可能被中间设备断开", "Saves power, but idle connections may be dropped on the way"),
			func() bool { return u.shownSettings().DisableKeepAlive }, func(s *settings.Settings, on bool) { s.DisableKeepAlive = on })
	})
	optGroup(p, i18n.T("测速", "Testing"), func() {
		optWide(p, i18n.T("测速地址", "Test URL"), i18n.T("Provider 健康检查用的地址；「其他流量」没改过测速站点时，也是它的主目标。其他路由在各自的节点列表里设置", "Used for provider health checks, and as Other's main target unless you changed its test sites. Other routes set theirs in their node list"), func() {
			u.optText(p, "testurl", i18n.T("测速地址", "Test URL"), func() string { return u.shownSettings().TestURL }, 0, func(v string) {
				v = strings.TrimSpace(v)
				u.setOpt(func(s *settings.Settings) { s.TestURL = v })
			})
		})
		optWide(p, i18n.T("下载测速文件", "Download test file"), i18n.T("「测下载」经节点下载的文件，要够大，能下几秒；可以换成你常用的下载源。留空用默认的", "The file Downloads fetches through each node. It should be big enough to take a few seconds; your usual download source works too. Empty uses the default"), func() {
			u.optText(p, "downloadurl", i18n.T("下载测速文件", "Download test file"), func() string { return u.shownSettings().DownloadURL }, 0, func(v string) {
				v = strings.TrimSpace(v)
				u.setOpt(func(s *settings.Settings) { s.DownloadURL = v })
			})
		})
		optWide(p, i18n.T("订阅 User-Agent", "Subscription User-Agent"), i18n.T("下载订阅时发送的客户端标识；有的服务商会按它放行", "The client identity sent when downloading subscriptions; some services use it to allow access"), func() {
			u.optText(p, "subua", i18n.T("订阅 User-Agent", "Subscription User-Agent"), func() string { return u.shownSettings().SubscriptionUserAgent }, 0, func(v string) {
				u.setOpt(func(s *settings.Settings) { s.SubscriptionUserAgent = strings.TrimSpace(v) })
			}, fieldOpts{placeholder: "clash.meta/v1.19.34"})
		})

		for _, n := range []struct {
			key, zh, en, dzh, den, unit string
			get                         func(settings.Settings) int
			set                         func(*settings.Settings, int)
		}{
			{"urltest", "自动测速间隔", "Test interval", "「自动」多久测一次所有节点", "How often Auto tests every node", i18n.T("秒", "s"),
				func(s settings.Settings) int { return s.URLTestInterval }, func(s *settings.Settings, v int) { s.URLTestInterval = v }},
			{"tolerance", "切换容差", "Tolerance", "别的节点快过这么多，「自动」才换过去", "How much faster another node must be before Auto switches", "ms",
				func(s settings.Settings) int { return s.URLTestTolerance }, func(s *settings.Settings, v int) { s.URLTestTolerance = v }},
			{"health", "健康检查间隔", "Health check interval", "Provider 多久检查一次节点是否可用", "How often providers check that their nodes work", i18n.T("秒", "s"),
				func(s settings.Settings) int { return s.HealthInterval }, func(s *settings.Settings, v int) { s.HealthInterval = v }},
		} {
			optRow(p, i18n.T(n.zh, n.en), i18n.T(n.dzh, n.den), func() {
				u.optNumber(p, n.key, i18n.T(n.zh, n.en), func() int { return n.get(u.shownSettings()) }, n.unit, func(v int) {
					u.setOpt(func(s *settings.Settings) { n.set(s, v) })
				})
			})
		}
	})
}

func (u *UI) dnsSection(p *pal, _ settings.Settings) {
	tunOn := func() bool { return u.snap.Get().Takeover.Tun.Status == "on" }
	sectionNote(p, func() string {
		if tunOn() {
			return i18n.T("TUN 开着，内置 DNS 总是启用", "TUN is on, so the built-in DNS is always on")
		}
		return i18n.T("域名怎么解析成 IP", "How domains resolve to IPs")
	})
	optGroup(p, "", func() {
		u.optSwitch(p, "dns", i18n.T("内置 DNS", "Built-in DNS"), i18n.T("不开 TUN 时也由 mihomo 解析域名，而不是系统", "Let mihomo resolve domains instead of the system, even without TUN"),
			func() bool { return u.shownSettings().DNS || tunOn() }, func(s *settings.Settings, on bool) { s.DNS = on }, tunOn)
		optRow(p, i18n.T("增强模式", "Enhanced mode"), i18n.T("fake-ip 更快；redir-host 返回真实 IP，兼容性更好", "fake-ip is faster; redir-host returns real IPs and is more compatible"), func() {
			u.optChoice(p, "dnsmode", i18n.T("增强模式", "Enhanced mode"), core.DNSModes, func() string { return u.shownSettings().DNSMode }, func(v string) {
				u.setOpt(func(s *settings.Settings) { s.DNSMode = v })
			})
		})
		optShow(func() bool { return u.shownSettings().DNSMode == "fake-ip" }, func() {
			optRow(p, i18n.T("Fake-IP 网段", "Fake-IP range"), i18n.T("分给域名的假地址从这里取", "Where the fake addresses for domains come from"), func() {
				u.optText(p, "fakerange", i18n.T("Fake-IP 网段", "Fake-IP range"), func() string { return u.shownSettings().FakeIPRange }, 150, func(v string) {
					v = strings.TrimSpace(v)
					u.setOpt(func(s *settings.Settings) { s.FakeIPRange = v })
				})
			})
			optWide(p, i18n.T("Fake-IP 过滤", "Fake-IP filter"), i18n.T("这些域名拿真实 IP，如 +.lan、time.*.com", "These domains get real IPs, as +.lan or time.*.com"), func() {
				u.optList(p, "fakefilter", i18n.T("Fake-IP 过滤", "Fake-IP filter"), func() []string { return u.shownSettings().FakeIPFilter }, func(v []string) {
					u.setOpt(func(s *settings.Settings) { s.FakeIPFilter = v })
				})
			})
		})
	})
	optGroup(p, i18n.T("服务器", "Servers"), func() {
		for _, l := range []optListOf{
			{"ns", "上游服务器", "Upstream servers", "DoH、DoT 链接或 IP", "DoH or DoT links, or IPs",
				func(s settings.Settings) []string { return s.Nameservers }, func(s *settings.Settings, v []string) { s.Nameservers = v }},
			{"defns", "引导服务器", "Bootstrap servers", "解析上面服务器自己的域名，要写 IP", "Resolve the servers above by name; must be IPs",
				func(s settings.Settings) []string { return s.DefaultNameservers }, func(s *settings.Settings, v []string) { s.DefaultNameservers = v }},
			{"fallback", "备用服务器", "Fallback servers", "上游的结果不可信时（如境外 IP）改问它们；可留空", "Asked when the upstream answer looks wrong, as a foreign IP; may be empty",
				func(s settings.Settings) []string { return s.Fallback }, func(s *settings.Settings, v []string) { s.Fallback = v }},
			{"proxyns", "节点域名服务器", "Servers for node names", "只用来解析节点的地址；可留空", "Only resolve the nodes' addresses; may be empty",
				func(s settings.Settings) []string { return s.ProxyNameservers }, func(s *settings.Settings, v []string) { s.ProxyNameservers = v }},
			{"proxypolicy", "节点域名策略", "Policy for node names", "域名=服务器，只用来解析这些节点的地址，如 +.example.com=https://dns.example/dns-query；其余节点照旧", "domain=server, only for these nodes' addresses, as +.example.com=https://dns.example/dns-query; other nodes stay as they are",
				func(s settings.Settings) []string { return s.ProxyNameserverPolicy }, func(s *settings.Settings, v []string) { s.ProxyNameserverPolicy = v }},
			{"directns", "直连域名服务器", "Servers for direct connections", "解析走直连的域名；留空用上游服务器，写 system 用系统的 DNS", "Resolve names that connect directly; empty uses the upstream servers, system the system's DNS",
				func(s settings.Settings) []string { return s.DirectNameservers }, func(s *settings.Settings, v []string) { s.DirectNameservers = v }},
			{"policy", "域名策略", "Nameserver policy", "域名=服务器，如 +.corp.example=10.0.0.53；同一域名可写多条", "domain=server, as +.corp.example=10.0.0.53; a domain may repeat",
				func(s settings.Settings) []string { return s.NameserverPolicy }, func(s *settings.Settings, v []string) { s.NameserverPolicy = v }},
		} {
			u.optListRow(p, l)
		}
		u.optSwitch(p, "respect", i18n.T("遵循规则", "Respect rules"), i18n.T("DNS 查询也按分流规则走代理；要先填节点域名服务器", "DNS queries follow the routing rules too; needs servers for node names"),
			func() bool { return u.shownSettings().RespectRules }, func(s *settings.Settings, on bool) { s.RespectRules = on })
		u.optSwitch(p, "h3", i18n.T("优先 HTTP/3", "Prefer HTTP/3"), i18n.T("DoH 服务器支持时用 HTTP/3", "Use HTTP/3 with DoH servers that support it"),
			func() bool { return u.shownSettings().PreferH3 }, func(s *settings.Settings, on bool) { s.PreferH3 = on })
	})
	optGroup(p, "Hosts", func() {
		u.optSwitch(p, "usehosts", i18n.T("使用 Hosts", "Use hosts"), i18n.T("先查下面的 Hosts", "Look up the hosts below first"),
			func() bool { return u.shownSettings().UseHosts }, func(s *settings.Settings, on bool) { s.UseHosts = on })
		u.optSwitch(p, "syshosts", i18n.T("使用系统 Hosts", "Use the system's hosts"), i18n.T("也查 /etc/hosts", "Look up /etc/hosts too"),
			func() bool { return u.shownSettings().UseSystemHosts }, func(s *settings.Settings, on bool) { s.UseSystemHosts = on })
		u.optListRow(p, optListOf{"hosts", "Hosts", "Hosts", "域名=IP，如 router.lan=192.168.1.1", "domain=IP, as router.lan=192.168.1.1",
			func(s settings.Settings) []string { return s.Hosts }, func(s *settings.Settings, v []string) { s.Hosts = v }})
		optRow(p, i18n.T("清除 DNS 缓存", "Flush DNS cache"), i18n.T("忘掉解析结果和 Fake-IP 映射，下次重新解析", "Forget resolved names and fake-ip mappings; they resolve again"), func() {
			u.optAction(p, "flush", i18n.T("清除", "Flush"), i18n.T("已清除 DNS 缓存", "DNS cache flushed"), func() error { return u.app.flushDNS() })
		})
	})
}

// optListOf is a list option as a section lists it: its key, its name and
// what it does in either language, and its field of the settings.
type optListOf struct {
	key, zh, en, dzh, den string
	get                   func(settings.Settings) []string
	set                   func(*settings.Settings, []string)
}

// optListRow is l's row: its words, and its list under them.
func (u *UI) optListRow(p *pal, l optListOf) {
	title := i18n.T(l.zh, l.en)
	optWide(p, title, i18n.T(l.dzh, l.den), func() {
		u.optList(p, l.key, title, func() []string { return l.get(u.shownSettings()) }, func(v []string) {
			u.setOpt(func(s *settings.Settings) { l.set(s, v) })
		})
	})
}

func (u *UI) snifferSection(p *pal, _ settings.Settings) {
	sectionNote(p, i18n.T("从流量里读出域名，让只有 IP 的连接也能按域名分流", "Read domains from the traffic, so connections with only an IP route by domain too"))
	optGroup(p, "", func() {
		u.optSwitch(p, "sniff", i18n.T("域名嗅探", "Sniffing"), i18n.T("读 HTTP 的 Host、TLS 和 QUIC 的 SNI", "Read HTTP's Host, and TLS's and QUIC's SNI"),
			func() bool { return u.shownSettings().Sniff }, func(s *settings.Settings, on bool) { s.Sniff = on })
		u.optSwitch(p, "override", i18n.T("覆盖目标地址", "Override destination"), i18n.T("用嗅到的域名替换连接的目标，而不只用来匹配规则", "Connect to the sniffed domain, not only match rules with it"),
			func() bool { return u.shownSettings().SniffOverride }, func(s *settings.Settings, on bool) { s.SniffOverride = on })
		u.optSwitch(p, "forcedns", i18n.T("强制 DNS 映射", "Force DNS mapping"), i18n.T("经 DNS 映射来的连接也嗅探", "Sniff connections mapped by DNS too"),
			func() bool { return u.shownSettings().SniffForceDNSMapping }, func(s *settings.Settings, on bool) { s.SniffForceDNSMapping = on })
		u.optSwitch(p, "pureip", i18n.T("嗅探纯 IP", "Sniff pure IPs"), i18n.T("直接连 IP 的连接也嗅探", "Sniff connections made straight to an IP"),
			func() bool { return u.shownSettings().SniffParsePureIP }, func(s *settings.Settings, on bool) { s.SniffParsePureIP = on })
	})
	optGroup(p, i18n.T("端口", "Ports"), func() {
		for _, pr := range []struct {
			key, name string
			get       func(settings.Settings) []string
			set       func(*settings.Settings, []string)
		}{
			{"shttp", "HTTP", func(s settings.Settings) []string { return s.SniffHTTP }, func(s *settings.Settings, v []string) { s.SniffHTTP = v }},
			{"stls", "TLS", func(s settings.Settings) []string { return s.SniffTLS }, func(s *settings.Settings, v []string) { s.SniffTLS = v }},
			{"squic", "QUIC", func(s settings.Settings) []string { return s.SniffQUIC }, func(s *settings.Settings, v []string) { s.SniffQUIC = v }},
		} {
			optWide(p, pr.name, i18n.T("在这些端口上嗅探 ", "Sniff ")+pr.name+i18n.T("，如 443 或 8080-8880", " on these ports, as 443 or 8080-8880"), func() {
				u.optList(p, pr.key, pr.name, func() []string { return pr.get(u.shownSettings()) }, func(v []string) {
					u.setOpt(func(s *settings.Settings) { pr.set(s, v) })
				})
			})
		}
		u.optListRow(p, optListOf{"sskip", "跳过", "Skip", "这些域名不嗅探，如 +.push.apple.com", "Domains never sniffed, as +.push.apple.com",
			func(s settings.Settings) []string { return s.SniffSkip }, func(s *settings.Settings, v []string) { s.SniffSkip = v }})
	})
}

func (u *UI) tunSection(p *pal, _ settings.Settings) {
	sectionNote(p, func() string {
		if onMobile { // the one way there: nothing to pick
			return i18n.T("VPN 靠它承载所有应用的流量", "How the VPN carries every app's traffic")
		}
		return u.homeTab("在「主控」页的接管里选用", "Picked under Takeover on the Control page", "在「总控」页的接管里选用", "Picked under Takeover on the Control page")
	})
	optGroup(p, "", func() {
		if onIOS {
			// The system's own on-demand rule for the VPN, as the Flutter app
			// had it: set as the tunnel starts (iosvpn.VPN.Start).
			u.optSwitch(p, "ondemand", i18n.T("断线后自动接管", "Reconnect automatically"), i18n.T("网络恢复或切换后自动重连，下次开启 VPN 时生效", "Reconnects when the network returns or changes; applies the next time the VPN turns on"),
				func() bool { return u.shownSettings().VPNOnDemand }, func(s *settings.Settings, on bool) { s.VPNOnDemand = on })
		}
		// A phone's system has no system proxy, and its VPN names the device
		// (Android's VpnService, iOS's packet tunnel): neither row is there.
		if !mobileRows {
			u.optToggle(p, "both", i18n.T("同时开系统代理", "System proxy too"), i18n.T("TUN 开着时也设置系统代理", "Set the system proxy too while TUN is on"),
				func() bool { s := u.shownSettings(); return s.SystemProxy && s.Tun },
				func() bool { return u.pending("entry:sys") || u.pending("entry:tun") }, func(on bool) {
					if u.app != nil {
						u.do(func() error { return u.app.setBoth(on) })
					}
				})
		}
		optRow(p, i18n.T("协议栈", "Stack"), i18n.T("mixed：TCP 用 system，UDP 用 gVisor；mips：内核自己的协议栈", "mixed: system for TCP, gVisor for UDP; mips: the core's own stack"), func() {
			u.optChoice(p, "stack", i18n.T("协议栈", "Stack"), core.TunStacks, func() string { return u.shownSettings().TunStack }, func(v string) {
				u.setOpt(func(s *settings.Settings) { s.TunStack = v })
			})
		})
		u.optSwitch(p, "strict", i18n.T("严格路由", "Strict route"), i18n.T("不让流量绕过 TUN；可能影响访问局域网", "Keep traffic from going around TUN; may affect reaching the LAN"),
			func() bool { return u.shownSettings().StrictRoute }, func(s *settings.Settings, on bool) { s.StrictRoute = on })
		u.optSwitch(p, "autoif", i18n.T("自动选择网卡", "Detect interface"), i18n.T("出站跟着系统的默认网卡走", "Send traffic out by the system's default interface"),
			func() bool { return u.shownSettings().AutoDetectInterface }, func(s *settings.Settings, on bool) { s.AutoDetectInterface = on })
		u.optSwitch(p, "einat", i18n.T("端点独立 NAT", "Endpoint-independent NAT"), i18n.T("改善游戏和语音通话的 UDP；略增开销", "Better UDP for games and calls, at a little cost"),
			func() bool { return u.shownSettings().EndpointIndependentNAT }, func(s *settings.Settings, on bool) { s.EndpointIndependentNAT = on })
		if !mobileRows {
			optRow(p, i18n.T("网卡名", "Device"), i18n.T("TUN 网卡的名字，如 utun1024；留空由系统分配", "The TUN device's name, as utun1024; empty lets the system pick"), func() {
				u.optText(p, "device", i18n.T("网卡名", "Device"), func() string { return u.shownSettings().TunDevice }, 120, func(v string) {
					v = strings.TrimSpace(v)
					u.setOpt(func(s *settings.Settings) { s.TunDevice = v })
				}, fieldOpts{placeholder: i18n.T("自动", "Automatic")})
			})
		}
		optRow(p, "MTU", i18n.T("一个包最大多少字节", "The largest packet, in bytes"), func() {
			u.optNumber(p, "mtu", "MTU", func() int { return u.shownSettings().TunMTU }, "", func(v int) {
				u.setOpt(func(s *settings.Settings) { s.TunMTU = v })
			})
		})
		takeDNS := func() bool { return !u.shownSettings().TunKeepDNS }
		if osDNS.firewall {
			u.optSwitch(p, "sysdns", i18n.T("接管系统 DNS", "Take over system DNS"), i18n.T("TUN 开着时用防火墙挡住发往其他 DNS 服务器（如路由器）的查询，让查询都进 TUN；内核停下时一起撤掉。会顺带打开严格路由", "While TUN is on, the firewall stops queries to other DNS servers (as the router's), so that they all enter TUN; gone when the core stops. Turns on strict route with it"),
				takeDNS, func(s *settings.Settings, on bool) { s.TunKeepDNS = !on })
		} else if osDNS.supported {
			u.optSwitch(p, "sysdns", i18n.T("接管系统 DNS", "Take over system DNS"), i18n.T("TUN 开着时把各网络服务的 DNS 设为 1.0.0.1 等公网地址，让查询进 TUN；关闭 TUN 或退出时还原", "While TUN is on, set every network service's DNS to public addresses such as 1.0.0.1, so that queries enter TUN; put back when TUN goes off or Bowel quits"),
				takeDNS, func(s *settings.Settings, on bool) { s.TunKeepDNS = !on })
		}
		u.optListRow(p, optListOf{"hijack", "DNS 劫持", "DNS hijack", "发到这些地址的 DNS 查询交给 mihomo，如 any:53", "DNS queries to these addresses go to mihomo, as any:53",
			func(s settings.Settings) []string { return s.DNSHijack }, func(s *settings.Settings, v []string) { s.DNSHijack = v }})
	})
}

func (u *UI) geoSection(p *pal, _ settings.Settings) {
	sectionNote(p, i18n.T("GEOIP、GEOSITE 规则用的地址库", "The databases GEOIP and GEOSITE rules look up"))
	optGroup(p, "", func() {
		if !onIOS { // the tunnel's core downloads none by itself (tunnelConfig)
			u.optSwitch(p, "geoauto", i18n.T("自动更新", "Update automatically"), i18n.T("按下面的间隔重新下载", "Download them again at the interval below"),
				func() bool { return u.shownSettings().GeoAutoUpdate }, func(s *settings.Settings, on bool) { s.GeoAutoUpdate = on })
			optRow(p, i18n.T("更新间隔", "Interval"), i18n.T("多久下载一次", "How often to download them"), func() {
				u.optNumber(p, "geoint", i18n.T("更新间隔", "Interval"), func() int { return u.shownSettings().GeoUpdateInterval }, i18n.T("小时", "h"), func(v int) {
					u.setOpt(func(s *settings.Settings) { s.GeoUpdateInterval = v })
				})
			})
		}
		optRow(p, i18n.T("立即更新", "Update now"), i18n.T("从下面的地址重新下载，在后台进行", "Download again from the links below, in the background"), func() {
			u.optAction(p, "geonow", i18n.T("更新", "Update"), i18n.T("已开始下载，内核下载完会自动载入", "Downloading; the core loads the files when done"), func() error { return u.app.updateGeo() })
		})
	})
	optGroup(p, i18n.T("下载地址", "Links"), func() {
		for _, g := range []struct {
			key, name string
			get       func(settings.Settings) string
			set       func(*settings.Settings, string)
		}{
			{"geoip", "GeoIP", func(s settings.Settings) string { return s.GeoIPURL }, func(s *settings.Settings, v string) { s.GeoIPURL = v }},
			{"geosite", "GeoSite", func(s settings.Settings) string { return s.GeoSiteURL }, func(s *settings.Settings, v string) { s.GeoSiteURL = v }},
			{"mmdb", "MMDB", func(s settings.Settings) string { return s.MMDBURL }, func(s *settings.Settings, v string) { s.MMDBURL = v }},
		} {
			optWide(p, g.name, fmt.Sprintf(i18n.T("%s 的下载链接", "Where %s downloads from"), g.name), func() {
				u.optText(p, g.key, g.name, func() string { return g.get(u.shownSettings()) }, 0, func(v string) {
					v = strings.TrimSpace(v)
					u.setOpt(func(s *settings.Settings) { g.set(s, v) })
				})
			})
		}
	})
}

func (u *UI) controllerSection(p *pal, _ settings.Settings) {
	own := func() string { return u.snap.Get().ControllerTCP }
	sectionNote(p, func() string {
		if o := own(); o != "" {
			return i18n.T("Bowel 当前控制接口是 ", "Bowel's controller is ") + o + i18n.T("，外部面板可直接使用这里的地址和密钥", "; dashboards can use this address and the secret below")
		}
		return i18n.T("给 metacubexd、yacd 等网页面板一个控制接口", "A controller for web dashboards such as metacubexd and yacd")
	})
	taken := func() bool { return false }

	optGroup(p, "", func() {
		optRow(p, i18n.T("地址", "Address"), i18n.T("如 127.0.0.1:9090；留空关闭。0.0.0.0 会让局域网也能控制，要设密钥", "As 127.0.0.1:9090; empty is off. 0.0.0.0 lets the LAN control it too, so set a secret"), func() {
			u.optText(p, "ctl", i18n.T("地址", "Address"), func() string { return u.shownSettings().ExtController }, 170, func(v string) {
				v = strings.TrimSpace(v)
				u.setOpt(func(s *settings.Settings) { s.ExtController = v })
			}, fieldOpts{placeholder: i18n.T("关闭", "Off"), off: taken})
		})
		optRow(p, i18n.T("密钥", "Secret"), i18n.T("面板连接时要填的密钥", "What dashboards enter to connect"), func() {
			u.optText(p, "secret", i18n.T("密钥", "Secret"), func() string { return u.shownSettings().ExtSecret }, 170, func(v string) {
				v = strings.TrimSpace(v)
				u.setOpt(func(s *settings.Settings) { s.ExtSecret = v })
			}, fieldOpts{password: true, off: taken})
		})
	})
}

// aboutRows are what 关于 tells of Bowel and its core, as kv lists them.
func (u *UI) aboutRows() [][2]string {
	snap := u.snap.Get()
	cs := snap.Core
	ver := cs.Version
	if ver == "" {
		ver = "—"
	}
	state := coreStateWord(cs.State)
	if cs.Error != "" {
		state += " · " + firstLine(cs.Error)
	}
	path := snap.ConfigPath
	if path == "" {
		path = "—"
	}
	rows := [][2]string{
		{i18n.T("内核版本", "Core version"), ver},
		{i18n.T("内核状态", "Core state"), state},
		{i18n.T("运行配置", "Running config"), path},
		{i18n.T("代理内核", "Proxy core"), i18n.T("mihomo · GPL-3.0 · 不提供任何担保 · 许可证随应用附带，源码见 github.com/21stware/bowel/releases", "mihomo · GPL-3.0 · no warranty · license included in the app, source at github.com/21stware/bowel/releases")},
	}
	if snap.Core.Memory > 0 {
		rows = append(rows, [2]string{i18n.T("内核内存", "Core memory"), fmtBytes(snap.Core.Memory)})
	}
	if runtime.GOOS != "darwin" { // a Mac draws with its own PingFang
		rows = append(rows, [2]string{i18n.T("界面字体", "Interface font"), i18n.T("Raise Sans · 由 Figtree 与思源黑体合成 · SIL OFL 1.1 · 许可证随应用附带", "Raise Sans · made from Figtree and Noto Sans SC · SIL OFL 1.1 · license included in the app")})
	}
	return append(rows, [2]string{i18n.T("网络归属数据", "Network data"), i18n.T("本产品包含 MaxMind 制作的 GeoLite2 数据，来自 https://www.maxmind.com。", "This product includes GeoLite2 data created by MaxMind, available from https://www.maxmind.com.")})
}

func (u *UI) aboutSection(p *pal, _ settings.Settings) {
	optGroup(p, "", func() {
		if !searching() {
			top := float32(4)
			if onPad() { // within its card
				top = optCardX
			}
			ui.Row().Style(style.Align(style.Center), style.Gap(14), style.Padding(top, 0, 18, 0)).Children(func() {
				logoTile(p, 56)
				ui.Column().Style(style.Gap(2)).Children(func() {
					ui.Text("Bowel").Style(style.FontSize(textTitle), style.FontWeight(600), style.TextColor(p.ink))
					ui.Text(func() string {
						if v := u.snap.Get().Version; v != "" {
							return v
						}
						return "—"
					}).Style(style.FontSize(textBody), style.TextColor(p.mute))
				})
			})
			ui.Column().Style(style.Padding(4, 0, 14, 0), style.BorderColor(p.hair), ruleB(p)).Children(func() {
				// The rows as they are now: kv lays out words it is given.
				ui.DynamicOn(func() string { return fmt.Sprint(u.aboutRows()) }, func(string) { kv(p, ui.Untrack(u.aboutRows)) })
			})
		}
		optRow(p, i18n.T("项目主页", "Project"), i18n.T("源码、问题反馈和新版本在 GitHub 上，使用说明在 bowel.dev", "Source, issues and releases are on GitHub; the user guide is at bowel.dev"), func() {
			btn(p, "GitHub").Key("github").OnClick(func() { u.browse(projectURL) })
			btn(p, i18n.T("使用指南", "User guide")).Key("guide").OnClick(func() { u.browse(docsURL()) })
		})
		u.updateRow(p)
		optRow(p, i18n.T("运行配置", "Running config"), i18n.T("Bowel 生成、mihomo 正在用的配置文件", "The config file Bowel writes and mihomo runs on"), func() {
			btn(p, revealLabel()).Key("reveal").OnClick(func() {
				if u.app != nil {
					go func() {
						if err := u.app.revealConfig(); err != nil {
							u.settingsToast(err.Error())
						}
					}()
				}
			})
		})
	})
	optGroup(p, i18n.T("重置", "Reset"), func() {
		u.optDanger(p, "reset", i18n.T("恢复默认", "Restore defaults"), i18n.T("内核的选项回到 Bowel 的默认；端口、局域网、接管和语言不变", "The core's options go back to Bowel's defaults; the port, LAN, takeover and language stay"),
			i18n.T("恢复默认", "Restore defaults"), func() { u.setOpt((*settings.Settings).ResetCore) })
	})
}

// ---- Parts ----

// optScale is the settings' one type scale and row rhythm on a platform:
// a row's title, the line under it, a value or a control's word, a group's
// heading; how tall a row is at least, the room above and below its words,
// and between its words and its control. Every row of every section takes
// it, so a page reads in one rhythm.
type optScale struct {
	title, desc, value, head float32
	rowH, padY, gap          float32
}

var (
	// optDesk: the settings window.
	optDesk = optScale{title: textRow, desc: textMeta, value: textBody, head: textMeta, rowH: 52, padY: 11, gap: 18}
	// optPhone: a finger's rows (phoneRowH), the phone's type scale (ui_phone.go).
	optPhone = optScale{title: phoneTextRow, desc: phoneTextMeta, value: phoneTextBody, head: phoneTextMeta, rowH: phoneRowH, padY: 10, gap: 8}
	// optPad: a tablet's page, a finger's rows at the phone's type sizes.
	optPad = optScale{title: phoneTextRow, desc: phoneTextMeta, value: phoneTextBody, head: phoneTextMeta, rowH: 60, padY: space3, gap: space4}
	// optTVScale: read across a room, rows the remote lands on (useTVText).
	optTVScale optScale
)

// optSc is the scale the settings being made take. The window is made anew
// when it turns into a phone's, so it is read as they are made.
func optSc() optScale {
	switch {
	case optTV:
		return optTVScale
	case ui.Untrack(onPhone):
		return optPhone
	case onPad():
		return optPad
	}
	return optDesk
}

// optHeading starts a group of options within a section: a quiet word,
// in the muted ink (faint is for marks, not words), set apart above.
func optHeading(p *pal, s string) {
	if searching() {
		return
	}
	sc := optSc()
	p.word(s).Style(style.FontSize(sc.head), style.FontWeight(600), style.TextColor(p.mute), style.Padding(sc.rowH*0.42, 0, 2, 0))
}

// optGroup is a group of a section's options, under a heading if it has one:
// on a tablet a card with its rows parted by lines, as its system's settings
// have them; elsewhere the rows alone.
func optGroup(p *pal, title string, body func()) {
	if !onPad() || searching() {
		if title != "" {
			optHeading(p, title)
		}
		body()
		return
	}
	if title != "" {
		p.word(title).Style(style.FontSize(optPad.head), style.FontWeight(500), style.TextColor(p.mute), style.Padding(space4, optCardX, space2, optCardX))
	}
	cardFrame(ui.Column().Style(style.Margin(0, 0, padGutter, 0), style.NoShrink(true)), p).Children(func() {
		// The last row's line is cut off, at the card's sides nothing: a
		// control's ground goes past its word.
		ui.Column().Style(style.Overflow(style.Clip)).Children(func() {
			ui.Column().Style(style.Padding(0, optCardX), style.Margin(0, 0, -1, 0)).Children(body)
		})
	})
}

// optCardX is the room either side of a group's rows in its card.
const optCardX = 20

// optSub makes the options that depend on the one above them, in from its
// edge, only while they apply (show, a value or a binding). A search shows
// them always: it must find every option.
func optSub[V bool | func() bool](p *pal, show V, body func()) {
	if searching() {
		body()
		return
	}
	in := float32(16)
	if optTV {
		in = 28
	}
	optShow(show, func() { ui.Column().Style(style.Padding(0, 0, 0, in)).Children(body) })
}

// optLabel is an option's name and what it does, a value or a binding.
func optLabel[D string | func() string](p *pal, title string, desc D) ui.Element {
	sc := optSc()
	say := strOf(desc)
	weight := style.Weight(600)
	if onPad() {
		weight = 500 // as its system's: the larger size tells it from the line under it
	}
	return ui.Column().Style(style.Gap(2)).Children(func() {
		if f := optFind; f != nil && f.jump != nil {
			// Among search results, the title opens the option's page.
			jump := f.jump
			b := ui.ButtonBase().Key("title").Group().Style(style.AlignSelf(style.Start), style.Radius(p.r(radiusTag))).Label(title).
				Tooltip(i18n.T("在设置页中显示", "Show on its page"))
			b.OnClick(func() { jump(title) }).Children(func() {
				ui.Text(title).Style(style.FontSize(sc.title), style.FontWeight(600), style.TextColor(p.ink), style.GroupHover(style.TextColor(p.accentLine)))
			})
		} else {
			optFlash(ui.Text(title).Style(style.FontSize(sc.title), style.FontWeight(weight), style.TextColor(p.ink), style.AlignSelf(style.Start)), p, title, ui.Untrack(say))
		}
		if _, follows := any(desc).(func() string); follows || ui.Untrack(say) != "" {
			ui.Text(say).Style(style.FontSize(sc.desc), style.LineHeight(leadText), style.TextColor(p.mute))
		}
	})
}

// optLabelMinW is the narrowest an option's words get beside its control.
const optLabelMinW = 180

// optRow is an option with its control on the right; what it does, desc,
// a value or a binding.
func optRow[D string | func() string](p *pal, title string, desc D, control func()) {
	if !optMatch(title, ui.Untrack(strOf(desc))) {
		return
	}
	sc := optSc()
	if optTV {
		tvOptRow(p, title, ui.Untrack(strOf(desc)), control)
		return
	}
	// The words keep room for a few words a line; a control too wide to
	// leave them that, as the four languages on a narrow tablet, goes on a
	// line of its own under them. A phone's control keeps a finger's height.
	basis, ctl := float32(optLabelMinW), style.Of(style.Gap(6))
	if ui.Untrack(onPhone) {
		basis, ctl = 180, style.Of(style.MinHeight(phoneTap), style.Gap(8))
	}
	ui.Row().Style(style.Wrap(true), style.Gap(sc.gap), style.Padding(sc.padY, 0), style.MinHeight(sc.rowH), style.Align(style.Center), style.BorderColor(p.hair2), ruleRow()).Children(func() {
		optLabel(p, title, desc).Style(style.Grow(1), style.Basis(basis), style.MinWidth(0))
		hangs(ui.Row(), p, false, true).Style(style.NoShrink(true), ctl, style.Align(style.Center), style.MaxWidth(style.Percent(100))).Children(control)
	})
}

// optWide is an option whose control, a long text or a list, goes under it.
func optWide[D string | func() string](p *pal, title string, desc D, control func()) {
	if !optMatch(title, ui.Untrack(strOf(desc))) {
		return
	}
	sc := optSc()
	if optTV {
		tvOptWide(p, title, ui.Untrack(strOf(desc)), control)
		return
	}
	ui.Column().Style(style.Gap(sc.gap/2), style.Padding(sc.padY+1, 0), style.BorderColor(p.hair2), ruleRow()).Children(func() {
		optLabel(p, title, desc)
		ui.Row().Children(control)
	})
}

// optDangerFor is how long a destructive action waits for its second press.
const optDangerFor = 4 * time.Second

// optDanger is an option that takes something away: set apart under its
// own heading by the caller, its button in the signal color, and done only
// on a second press within optDangerFor, the button asking for it.
func (u *UI) optDanger(p *pal, key, title, desc, label string, run func()) {
	optRow(p, title, desc, func() {
		c := ui.Current()
		armed := ui.NewSignal(false)
		var disarm func()
		ui.OnCleanup(func() {
			if disarm != nil {
				disarm()
			}
		})
		word := func() string {
			if armed.Get() {
				return i18n.T("再按一次确认", "Press again to confirm")
			}
			return label
		}
		press := func() {
			if disarm != nil {
				disarm()
				disarm = nil
			}
			if armed.Peek() {
				armed.Set(false)
				run()
				return
			}
			armed.Set(true)
			disarm = c.After(optDangerFor, func() { armed.Set(false) })
		}
		// Asking for the second press, it is filled with the signal color
		// and its word white: the skin's onAccent is made for its accent.
		fill, black, white := p.signal, style.RGB(0, 0, 0), style.Hex("#ffffff")
		armedFace := style.When(armed.Get, style.Background(fill), style.BorderColor(fill),
			style.Pressed(style.Background(fill.Mix(black, .15)), style.BorderColor(fill.Mix(black, .15))))
		col := func() style.Color {
			if armed.Get() {
				return white
			}
			return p.signal
		}
		b := ui.ButtonBase().Key(key).Label(word)
		size := float32(ctlFont)
		switch {
		case !optTV && !ui.Untrack(onPhone):
			// The form controls' danger button (ui_controls.go).
			ctlFrame(b, p, ctlDanger, ctlS)
		case optTV:
			b.Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
				style.Height(52), style.Padding(0, 24), style.Radius(p.r(tvCardR)), style.BorderWidth(1), style.BorderColor(p.hair))
			tvFocusRoom(b, p)
			size = optSc().value - .5
		default: // a phone
			b.Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
				style.MinHeight(phoneTap), style.Padding(0, 16), style.Radius(p.r(radiusCard)), style.BorderWidth(1), style.BorderColor(p.hair))
			size = optSc().value - .5
		}
		b.Style(armedFace).OnClick(press).Children(func() {
			p.wordOf(word).Style(style.FontSize(size), style.FontWeight(600), style.TextColor(col), style.NoWrap(true))
		})
	})
}

// optSwitch is an option that is on or off in the settings: val, a
// binding, as the page is built once and a value given then would be what
// the switch goes back to whatever is saved since; what it does, desc, a
// value or a binding; and set, which changes it. It can't be changed while
// disabled, if given, says so.
func (u *UI) optSwitch[D string | func() string](p *pal, key, title string, desc D, val func() bool, set func(*settings.Settings, bool), disabled ...func() bool) {
	var off func() bool
	if len(disabled) > 0 {
		off = disabled[0]
	}
	u.optToggle(p, key, title, desc, val, off, func(on bool) {
		u.setOpt(func(s *settings.Settings) { set(s, on) })
	})
}

// optToggle is an option that is on or off, as val says, change taking the
// user's new value: a switch at the row's right; on a phone the whole row,
// a finger's size. It can't be changed while off, if given, says so.
func (u *UI) optToggle[D string | func() string](p *pal, key, title string, desc D, val func() bool, off func() bool, change func(bool)) {
	if ui.Untrack(onPhone) && !searching() {
		if off == nil {
			off = func() bool { return false }
		}
		u.phoneSwitch(p, key, title, strOf(desc), val, off, change)
		return
	}
	optRow(p, title, desc, func() {
		on := mirror(val, change)
		sw := onLine(toggle(p, on), p).Key(key).Label(title)
		if off != nil {
			sw.Disabled(off)
		}
	})
}

// optSegment is a choice among a few labels, sel the one chosen, followed,
// set taking the user's: a segmented control, or a menu for more than it
// takes (segFits); a list that opens on a phone or a TV (phoneChoice,
// tvChoiceBtn).
func (u *UI) optSegment(p *pal, key, title string, labels []string, sel func() int, set func(int)) {
	if optTV {
		optTVUI.tvChoiceBtn(p, key, title, labels, sel, set)
		return
	}
	if ui.Untrack(onPhone) {
		phoneChoice(p, key, title, labels, sel, set)
		return
	}
	if !segFits(labels) {
		u.optSelect(p, key, title, labels, labels, func() string { return labels[max(0, sel())] }, func(l string) { set(max(0, slices.Index(labels, l))) })
		return
	}
	cur := mirror(sel, set)
	seg := ui.SegmentedBase(cur)
	track := segTrack(seg.Group, p, ctlS).Key(key).Label(title)
	if flat(p) {
		track.Style(style.MarginRight(-ctlSegPad))
	}
	track.Children(func() {
		for i, l := range labels {
			s := seg.Segment()
			word := segItem(s, p, func() bool { return cur.Get() == i })
			s.Children(func() { ctlWord(p, l, p.ink2, 500).Style(word) })
		}
	})
}

// optChoice is a segmented choice among a few values, val the one chosen.
func (u *UI) optChoice(p *pal, key, title string, values []string, val func() string, set func(string)) {
	u.optSegment(p, key, title, values, func() int { return max(0, slices.Index(values, val())) }, func(i int) { set(values[i]) })
}

// optSelect is a drop-down choice among values, shown as labels, val the
// one chosen.
func (u *UI) optSelect(p *pal, key, label string, values, labels []string, val func() string, set func(string)) {
	at := func() int { return max(0, slices.Index(values, val())) }
	if optTV {
		u.tvChoiceBtn(p, key, label, labels, at, func(i int) { set(values[i]) })
		return
	}
	if ui.Untrack(onPhone) {
		phoneChoice(p, key, label, labels, at, func(i int) { set(values[i]) })
		return
	}
	cur := mirror(func() string { return labels[at()] }, func(l string) { set(values[max(0, slices.Index(labels, l))]) })
	selectMenu(p, cur, labels, nil).Key(key).Label(label).Style(style.Width(140))
}

// fieldOpts are what a text option may also be: a placeholder while it is
// empty, a password's dots, and off while off says so.
type fieldOpts struct {
	placeholder string
	hint        func() string // a placeholder that follows, in place of placeholder
	password    bool
	off         func() bool
}

// optText is a text option. It shows the saved value, followed, until it
// is edited, and keeps the edit on Enter or when the focus leaves it.
// width 0 fills the row.
func (u *UI) optText(p *pal, key, label string, saved func() string, width float32, commit func(string), opts ...fieldOpts) ui.Element {
	var o fieldOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	if optTV && !optTVField && optTVUI != nil {
		// A TV's row shows the value; OK opens the field in a panel.
		return optTVUI.tvEditBtn(p, key, label, saved, func(p *pal) {
			if optSecret[key] {
				o.password = true
			}
			u.optText(p, key, label, saved, 0, commit, o).AutoFocus()
		})
	}
	f := u.set.field(key)
	in := ui.TextInput(f.text)
	if o.hint != nil {
		in.Placeholder(o.hint)
	} else if o.placeholder != "" {
		in.Placeholder(o.placeholder)
	}
	if o.password {
		in.Password(true)
	}
	// keep keeps the edit, when there is one: as the field is left, or
	// the window closes on it.
	keep := func() {
		f.keep = nil
		if v := f.text.Peek(); strings.TrimSpace(v) != ui.Untrack(saved) {
			commit(v)
		}
	}
	in.OnChange(func() { f.keep = keep })
	in.OnSubmit(keep)
	in.OnFocusLeave(func() {
		keep()
		// What was kept, as saved; or, refused, what was saved before.
		f.text.Set(ui.Untrack(saved))
	})
	// The saved value, while the field is not being edited.
	ui.Watch(saved, func(v, _ string) {
		if !in.Focused() {
			f.text.Set(v)
		}
	})
	e := ctlField(in.Key(key).Label(label), p, ctlM).Style(style.Font("SF Mono, Menlo"))
	if o.off != nil {
		e.Disabled(o.off)
	}
	switch {
	case optTV:
		// Large enough to read across a room; OK opens it for typing.
		e.Style(style.MinHeight(48), style.Padding(10, 14), style.FontSize(optTVScale.value), style.Radius(p.r(radiusCard)))
		if width > 0 {
			width = max(width*1.6, 180)
		}
	case ui.Untrack(onPhone):
		e.Style(style.Height(phoneTap), style.Padding(0, 12), style.FontSize(phoneTextBody), style.Radius(p.r(radiusCard)))
		// One width for every short field, so their left edges line up
		// down a page; it fits beside the words at 360 wide.
		if width > 0 {
			width = optPhoneFieldW
		}
	}
	if width > 0 {
		e.Style(style.Width(width))
		if flat(p) { // a value at the row's end
			e.Style(style.TextAlign(style.End))
		}
	} else {
		e.Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
	}
	return e
}

// keepEdits keeps the edit of a field, as leaving it would: the window is
// closing, and with it the field.
func (u *UI) keepEdits() {
	u.set.closing = true
	defer func() { u.set.closing = false }()
	for _, f := range u.set.fields {
		if f.keep != nil {
			f.keep()
		}
	}
}

// optPhoneFieldW is a short text or number field's width on a phone.
const optPhoneFieldW = 140

// optNumber is a whole-number option, kept as optText keeps text, with
// its unit after it.
func (u *UI) optNumber(p *pal, key, label string, saved func() int, unit string, commit func(int)) {
	c := ui.Current()
	u.optText(p, key, label, func() string { return strconv.Itoa(saved()) }, 76, func(v string) {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			if !u.set.closing { // no window left to say it in
				c.Toast(label + i18n.T("要是整数", " must be a whole number"))
			}
			return
		}
		if n != ui.Untrack(saved) {
			commit(n)
		}
	})
	if unit != "" {
		ui.Text(unit).Style(style.FontSize(optSc().desc+0.5), style.TextColor(p.mute), style.MinWidth(26))
	}
}

// optList is a list option, saved its entries, followed: they show as
// chips; Enter or a comma adds what was typed, each chip's button takes it
// out. Every change applies.
func (u *UI) optList(p *pal, key, label string, saved func() []string, commit func([]string)) {
	if optTV && !optTVField && optTVUI != nil {
		// A TV's row shows the entries; OK opens the list in a panel.
		optTVUI.tvEditBtn(p, key, label, func() string { return strings.Join(saved(), ", ") }, func(p *pal) {
			u.optList(p, key, label, saved, commit)
		})
		return
	}
	f := u.set.field(key)
	ui.WatchFunc(saved, func(v, _ []string) { f.list.Set(slices.Clone(v)) }, slices.Equal)
	// An edit: its entries made clean, and kept.
	ui.WatchFunc(f.list.Get, func(v, _ []string) {
		var clean []string
		for _, e := range v {
			if e = strings.TrimSpace(e); e != "" {
				if k, v, ok := core.Pair(e); ok {
					e = k + "=" + v // "a = b" as "a=b"
				}
				clean = append(clean, e)
			}
		}
		if !slices.Equal(clean, ui.Untrack(saved)) {
			commit(clean)
		}
		if !slices.Equal(clean, v) {
			f.list.Set(clean)
		}
	}, slices.Equal)
	tf := ui.TokenField(f.list, []string(nil)).Label(label)
	tf.Key(key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(textBody))
	if optTV {
		tf.Style(style.MinHeight(48), style.FontSize(optTVScale.value), style.Radius(p.r(radiusCard)))
		tf.AutoFocus()
	} else if onPad() {
		tf.Style(style.MinHeight(ctlH(ctlM)), style.Padding(7, space3), style.Align(style.Center), style.FontSize(ctlWordSize()), style.Radius(p.r(ctlR)), controlEdge(p))
		hangs(fieldState(tf.Element, p), p, true, true)
		tf.Placeholder(i18n.T("输入后按回车添加", "Type, then Enter to add"))
	} else if ui.Untrack(onPhone) { // a finger's height, as optText's, and a word on how to add
		tf.Style(style.MinHeight(phoneTap), style.FontSize(phoneTextBody), style.Radius(p.r(radiusCard)))
		tf.Placeholder(i18n.T("输入后按回车添加", "Type, then Enter to add"))
	}
}

// setBusy says whether the action of the button keyed key runs. On the
// main thread.
func (u *UI) setBusy(key string, on bool) {
	u.set.busy.Update(func(m map[string]bool) map[string]bool {
		m = maps.Clone(m)
		if m == nil {
			m = map[string]bool{}
		}
		if on {
			m[key] = true
		} else {
			delete(m, key)
		}
		return m
	})
}

// actionBtn is the button of an action of the app, label, saying so while
// it runs (busy, followed). A TV's is its own size.
func actionBtn(p *pal, label string, busy func() bool) ui.Element {
	if optTV {
		return btn(p, label).Disabled(busy)
	}
	return busyButton(p, label, label+"…", ctlPlain, ctlS, busy)
}

// optAction is a button running an action of the app, which says when it
// is done.
func (u *UI) optAction(p *pal, key, label, done string, run func() error) {
	busy := func() bool { return u.set.busy.Get()[key] }
	actionBtn(p, label, busy).Key(key).OnClick(func() {
		if u.app == nil || u.set.busy.Peek()[key] {
			return
		}
		u.setBusy(key, true)
		go func() {
			err := run()
			u.settingsUpdate(func() {
				u.setBusy(key, false)
				if err != nil {
					u.setToast(err.Error())
				} else {
					u.setToast(done)
				}
			})
		}()
	})
}

// settingsPage is the settings as a page of the main window, on an
// Android tablet or a phone turned wide, where they have no window of
// their own: the settings window's sidebar of sections and its pane, as
// a list and its detail, which a wide screen has room for side by side.
func (u *UI) settingsPage(p *pal) {
	u.showSetToasts()
	u.settingsPane(p, true)
}
