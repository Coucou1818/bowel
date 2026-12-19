package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// The hero is the board's first cell: where traffic leaves now (the exit
// of the route group it shows, the switch that takes over), the mode, a
// line on what needs doing, and TUN. Expanded, the same head stays on top,
// on the cell's own paper, and under it are the mode, the takeover, the
// developer tools and their sources.

// heroUI is the state of the hero, the map and the 流量 and 接管 cells,
// beyond the snapshot: what is open in them and where the map looks.
type heroUI struct {
	// srcList: the 接管 cell's download sources are listed; srcOpen: the
	// source whose other ways are shown; srcAt: when they were last
	// looked at again.
	srcList *ui.Signal[bool]
	srcOpen *ui.Signal[string]
	srcAt   time.Time
	// goSec is the section of the 接管 cell the board asked for, brought
	// into view once the cell is open.
	goSec *ui.Signal[string]
	// ana is the expanded 分析's (ui_ana.go).
	ana anaState
	// The map's (ui_map.go): the expanded map's pan and zoom, the press
	// dragging it, and whether the pointer moved it since the eased
	// values were last set (they follow it at once); how wide the legend
	// is laid out (the places fit left of it); the values eased as it
	// paints.
	mapView *ui.Signal[mapView]
	// mapFocus is the place whose card is pointed at (mapEnd), or mapNoFocus.
	mapFocus *ui.Signal[string]
	mapPress *mapPress
	mapMoved bool
	legendW  *ui.Signal[float32]
	eases    map[string]*paintEase
	flows    map[string]*mapFlow // each route's comets
	head     mapHead             // the map behind the title bar (ui_map_sky.go)
	// The phone's open hero's bar (heroBar): how wide its exit is at the
	// bar's size, and, while the head is made, whether the bar shows the
	// exit, which the head then hides.
	barExitW  *ui.Signal[float32]
	exitInBar func() bool
}

func newHeroUI() heroUI {
	return heroUI{
		srcList: ui.NewSignal(false),
		srcOpen: ui.NewSignal(""),
		goSec:   ui.NewSignal(""),
		ana:     newAnaState(),
		mapView: ui.NewSignal(mapView{}), mapFocus: ui.NewSignal(mapNoFocus),
		legendW:  ui.NewSignal[float32](0),
		barExitW: ui.NewSignal[float32](0),
	}
}

// heroNow is what the hero shows of the group it shows and its exit, as
// the snapshot and the settings have it: its parts are made again as it
// changes, or bind to it.
type heroNow struct {
	rid, name, headline    string
	ok, bad, switching, on bool
	phone                  bool // for a phone's controls
	mode                   string
	nodes                  bool // there are nodes
	imported               bool // the rules are an imported config's
	byConfig               bool // a group of a config's, with no strategy of bowel's
	impName                string
	impRules, ruleCount    int
	direct, auto, locked   bool
	smartAuto              bool
	smartBestDelay         int
	smartBestNode          string
	smartActiveNode        string
	choosesExit            bool
	share, defShare        int // the group's and the default route's percent of today's traffic
	defDirect              bool
	// The system proxy taken over and changed by another app, or failed.
	hijacked, sysErr bool
	sysDetail        string
	lock             bool // the exit lock holds connections back
	// The exit, when ok.
	flag, place, src, net, typ, provider string
	delay                                int
	tested, refused, timedOut            bool
	hist                                 string // its last tests, as printed
}

func (u *UI) heroNow(p *pal, phone bool) heroNow {
	s := u.snap.Get()
	t := s.Takeover
	rid := u.heroRouteFor(phone)
	r, def := u.route(rid), u.route(routes.Default)
	n := heroNow{rid: rid, phone: phone, name: r.Name, switching: u.pending("node:" + rid), on: t.On, mode: s.Mode, nodes: len(s.Nodes) > 0, ruleCount: s.RuleCount,
		direct: r.Direct, auto: r.Auto, locked: r.Locked, smartAuto: r.SmartAuto, smartBestDelay: r.SmartBestDelay, smartBestNode: r.SmartBestNode, smartActiveNode: r.SmartActiveNode, choosesExit: routes.ChoosesExit(rid), share: sharePct(r.Share), defShare: sharePct(def.Share), defDirect: def.Direct,
		hijacked: t.On && t.System.Wanted && t.System.Status == "hijacked", sysErr: t.On && t.System.Wanted && t.System.Status == "error", sysDetail: t.System.Detail, lock: t.Lock != nil}
	var ex NodeView
	n.headline, ex, n.ok, n.bad = u.heroHeadline(rid, phone)
	n.byConfig = s.byConfig(rid)
	if s.Imported != nil {
		n.imported, n.impName, n.impRules = true, s.Imported.Name, s.Imported.Rules
	}
	if n.ok {
		n.flag, n.place, n.src, n.net = nodeFlag(ex), placeName(ex), ex.Where.Source, exitNet(ex.Where)
		n.typ, n.provider = ex.Type, u.providerName(ex.Provider)
		n.delay, n.tested, n.refused, n.timedOut = ex.Delay, ex.Tested, ex.Refused, p.timedOut(ex.Delay, ex.Tested)
		n.hist = fmt.Sprint(ex.History)
	}
	return n
}

// heroNowOf follows heroNow.
func (u *UI) heroNowOf(p *pal, phone bool) *ui.Memo[heroNow] {
	return ui.NewMemo(func() heroNow { return u.heroNow(p, phone) })
}

// heroEx is the exit n is of as it is, read where n said it changed.
func (u *UI) heroEx(n heroNow) NodeView {
	return ui.Untrack(func() NodeView { _, ex, _, _ := u.heroHeadline(n.rid, n.phone); return ex })
}

func sharePct(share float64) int { return int(share*100 + .5) }

// heroHeadline is the hero's big line, and whether it is a node's name.
func (u *UI) heroHeadline(rid string, phone bool) (text string, ex NodeView, ok bool, bad bool) {
	s := u.snap.Get()
	r := u.route(rid)
	chosen := rid != routes.Default
	ex, ok = u.heroExit(rid)
	text = i18n.T("直接连接", "Direct")
	switch {
	case !s.Takeover.On && phone:
		// A phone's controls show the exit as it would be: only its state
		// line says it is off.
		ex, ok = u.phoneExit(rid)
		switch {
		case ok:
			text = ex.Display
		case len(s.Nodes) == 0 && s.Mode != "direct":
			text = i18n.T("还没有节点", "No nodes yet")
		case s.Mode == "direct":
		case chosen && r.Direct:
			text = noNodeWord(r)
		default:
			text = u.exitWord(r)
		}
	case !s.Takeover.On:
		text = i18n.T("未接管", "Not taken over")
	case s.Takeover.System.Wanted && s.Takeover.System.Status == "hijacked":
		text, bad = i18n.T("接管失效", "Takeover lost"), true
	case ok:
		text = ex.Display
	case r.SmartAuto:
		text = i18n.T("智能选路", "Smart")
	case len(s.Nodes) == 0 && s.Mode != "direct":
		text = i18n.T("还没有节点", "No nodes yet")
	case chosen && r.Direct:
		text = noNodeWord(r)
	case chosen && s.Mode != "direct":
		text = u.exitWord(r) // no node it can use
	}
	return text, ex, ok, bad
}

// heroStateLine is the line beside BOWEL: whether bowel takes over, and
// where the hero's group goes, which a press there changes.
func (u *UI) heroStateLine(p *pal) ui.Element {
	say := func(text string, col style.Color) {
		ui.Text(text).Style(style.FontSize(textMeta), style.FontWeight(500), style.TextColor(col), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
	}
	// lead is a word that keeps whole: narrow, the words after it give way
	// first, never "正…".
	lead := func(text string, col style.Color) {
		ui.Text(text).Style(style.FontSize(textMeta), style.FontWeight(500), style.TextColor(col), style.NoWrap(true), style.NoShrink(true))
	}
	type look struct {
		busy, hijacked, on bool
		mode               string
	}
	return ui.Row().Key("hero-state").Style(style.Gap(5), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
		ui.DynamicOn(func() look {
			s := u.snap.Get()
			t := s.Takeover
			return look{u.pending("takeover"), t.On && t.System.Wanted && t.System.Status == "hijacked", t.On, s.Mode}
		}, func(l look) {
			switch {
			case l.busy && !l.on: // the settings say where it goes
				shimmer(ui.Text(i18n.T("正在关闭…", "Turning off…")).Style(style.FontSize(textMeta), style.FontWeight(500), style.TextColor(p.ink2), style.NoWrap(true)), true, p)
			case l.busy:
				shimmer(ui.Text(i18n.T("正在接管…", "Taking over…")).Style(style.FontSize(textMeta), style.FontWeight(500), style.TextColor(p.ink2), style.NoWrap(true)), true, p)
			case l.hijacked:
				say(i18n.T("系统代理被改了", "The system proxy was changed"), p.signal)
			case !l.on:
				say(i18n.T("所有应用直接上网", "Apps go online directly"), p.mute)
			case l.mode == "direct":
				say(i18n.T("正在接管 · 直连模式", "Taking over · Direct mode"), p.ink2)
			default:
				w := i18n.T("正在接管 ·", "Taking over ·")
				if l.mode == "global" {
					w = i18n.T("正在接管 · 全局 ·", "Taking over · Global ·")
				}
				lead(w, p.ink2)
				u.heroGroupMenu(p)
				if l.mode == "rule" && !p.largeText {
					say(i18n.T("从这里出去", "leaves here"), p.ink2)
				}
			}
		})
	})
}

// heroSwitch is the switch that takes over, shared by every view of the
// hero so that it moves with the cell instead of fading out and in.
func (u *UI) heroSwitch(p *pal) ui.Element {
	return u.share(heroSwitchMatch{}, "switch", func() ui.Element {
		return u.takeoverSwitch(p, bigToggle).Key("takeover")
	})
}

// takeoverSwitch is a switch, made by mk, that turns taking over.
func (u *UI) takeoverSwitch(p *pal, mk func(*pal, *ui.Signal[bool]) ui.Element) ui.Element {
	return appSwitchOf(mk, p, func() bool { return u.snap.Get().Takeover.On }, func(on bool) {
		if u.app != nil {
			u.do(func() error { return u.app.setTakeover(on) })
		}
	}).Label(i18n.T("接管", "Take over")).Disabled(func() bool { return u.pending("takeover") }).Style(style.NoShrink(true))
}

// heroState is heroStateLine, shared by the views of the hero as the
// switch is.
func (u *UI) heroState(p *pal) ui.Element {
	return u.share(heroStateMatch{}, "state", func() ui.Element { return u.heroStateLine(p) })
}

// heroGroupMenu is the name of the group the hero shows; pressed, it lists
// the groups it can show.
func (u *UI) heroGroupMenu(p *pal) {
	phone := ui.Untrack(onPhone)
	type look struct {
		rid, name, mode string
		plain           bool
	}
	ui.DynamicOn(func() look {
		rid := u.heroRouteFor(phone)
		return look{rid, u.route(rid).Name, u.snap.Get().Mode, phone && !u.phoneHeroPicks()}
	}, func(l look) {
		if l.plain {
			// The phone's global mode: all traffic leaves by this one.
			name := l.name
			switch l.mode {
			case "global":
				name += " · " + i18n.T("全局模式", "Global mode")
			case "direct":
				name = i18n.T("直连模式", "Direct mode")
			}
			ui.Text(name).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
			return
		}
		say := i18n.T("换一个路由组显示", "Show another route group")
		lit := style.Background(p.ink.Alpha(.06))
		b := ui.ButtonBase().Key("hero-route").Style(style.Direction(style.Horizontal), style.Gap(4), style.Align(style.Center), style.Padding(1, 6), style.Margin(-1, -2), style.Radius(p.r(radiusTag)), style.Pressed(lit)).
			Label(say).Tooltip(say)
		b.Children(func() {
			ui.Text(l.name).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
			chevron(p.ink2, false)
		})
		b.Menu(func(m *ui.Menu) {
			m.MaxWidth(340)
			m.Item(i18n.T("这里显示哪个路由组的出口：", "Show the exit of:")).Disabled(true)
			for _, r := range u.heroChoices() {
				m.Item(r.Name).Radio(r.ID == l.rid).Trailing(u.routeExit(r)).OnClick(func() {
					if r.ID != l.rid {
						u.setHeroRoute(r.ID)
					}
				})
			}
		})
	})
}

// heroExitText is the exit's name, size big, in the hero: in the accent's
// ink on the skin's block, shimmering while it switches.
func heroExitText(p *pal, now *ui.Memo[heroNow], size float32, switching, block bool) ui.Element {
	headline := func() string { return now.Get().headline }
	t := disp(ui.Text(headline), p).Style(style.FontSize(size), style.FontWeight(600), style.LetterSpacing(-.8*size/heroBig), style.TextColor(func() style.Color {
		n := now.Get()
		switch {
		case n.bad:
			return p.signal
		case !n.on:
			return p.mute
		}
		return p.ink
	}), style.MaxLines(1), style.Ellipsis("…")).Tooltip(headline).ContentTransition(morphText)
	shimmer(t, switching, p)
	if block {
		t.Style(style.TextColor(p.onAccent)) // while switching too
	}
	return t
}

// heroBlock is a node's name in the skin's box, or on its block, which
// hugs the flag and the name.
func heroBlock(p *pal, ex NodeView, size float32, text func(block bool) ui.Element) {
	block := p.pick == "block"
	box := flagged(p, ex, size, func() { text(block).Style(style.Shrink(1), style.MinWidth(0)) }).Style(style.Padding(4, 10), style.Shrink(1), style.MinWidth(0))
	if block {
		box.Style(style.Background(p.accent))
	} else {
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			if p.draws("exit") {
				drawFace(pt, r, p, "exit", true, "")
				return
			}
			bracketBox(pt, r, p.accentLine, true)
		})
	}
}

// heroExitLook is what the exit's element is made by: its text and color
// follow the hero as bindings.
type heroExitLook struct {
	ok        bool
	flag      string
	size      float32
	switching bool
}

// heroHead is what both the hero's views have on top: BOWEL and the state,
// the exit with the switch, and the line under it. room is the head's
// width.
func (u *UI) heroHead(p *pal, expanded bool, room float32) {
	phone := ui.Untrack(onPhone)
	now := u.heroNowOf(p, phone)
	inBar := u.hero.exitInBar
	// The logo and the state on top of the board's hero; expanded, the
	// exit says it in a third smaller type and that line leaves, up with
	// the board's view as it folds (the group's menu goes to its share).
	if !expanded {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			u.heroLogo(p, 15)
			u.heroState(p)
		})
	}
	big, small, top := float32(38), float32(24), float32(10)
	if expanded {
		big, small, top = 26, 20, 0
	}
	ui.Row().Style(style.Gap(14), style.Margin(top, 0, 0, 0), style.Align(style.Center)).Children(func() {
		ui.DynamicOn(func() heroExitLook {
			n := now.Get()
			fit := room - 64 // the switch and the gap
			if n.ok && p.pick != "" {
				fit -= 10 // the far padding of the box or block round the name
			}
			size, _ := p.heroSize(n.headline, fit, n.ok, big, small)
			return heroExitLook{n.ok, n.flag, size, n.switching}
		}, func(l heroExitLook) {
			el := u.share(exitMatch{"default"}, "exit", func() ui.Element {
				text := func(block bool) ui.Element { return heroExitText(p, now, l.size, l.switching, block) }
				ex := u.heroEx(ui.Untrack(now.Get))
				if l.ok && p.pick != "" {
					// A node's name in the skin's box, or on its block,
					// which juts out of the column so that the flag stays
					// in line with what is under it.
					return ui.Row().Style(style.Margin(-4, 0, -4, -10), style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						heroBlock(p, ex, l.size, text)
					})
				}
				if l.ok {
					return flagged(p, ex, l.size, func() { text(false).Style(style.Shrink(1), style.MinWidth(0)) }).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
				}
				return text(false).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
			})
			if inBar != nil { // the bar's copy shows it
				el.Style(ui.LiveOpacity(func() float32 {
					if inBar() {
						return 0
					}
					return 1
				}))
			}
			if expanded {
				heroExit = heroExitAt{el: el, size: l.size}
			}
		})
		u.heroSwitch(p)
	})
	// The line under the exit: where it is, what it is, how steady. Not
	// taken over, the headline says it all.
	ui.Row().Key("hero-deck").Style(style.Gap(8), style.MarginTop(func() float32 {
		if n := now.Get(); n.switching || n.bad || n.on {
			return 8
		}
		return 0
	}), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		line := func(text string, col style.Color) {
			ui.Text(text).Style(style.FontSize(textBody), style.TextColor(col), style.MaxLines(2), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		}
		ui.DynamicOn(now.Get, func(n heroNow) {
			switch {
			case n.switching:
				shimmer(ui.Text(i18n.T("正在切换并测速…", "Switching and testing…")).Style(style.FontSize(textBody), style.TextColor(p.ink2)), true, p)
			case n.bad:
				line(i18n.T("网页流量没有经过 Bowel", "Web traffic isn't going through Bowel"), p.ink2)
			case !n.on:
			case n.ok:
				ex := u.heroEx(n)
				ui.Text(n.place).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.NoWrap(true), style.NoShrink(true))
				locTag(p, n.src)
				lead := "· "
				if n.typ != "" {
					lead += n.typ + " · "
				}
				ui.RichText(func() {
					ui.Text(lead+i18n.T("来自 ", "From ")).Style(style.FontSize(textBody), style.TextColor(p.ink2))
					ui.Text(n.provider).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
				}).
					Style(style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).Tooltip(n.provider)
				ui.Spacer()
				if hist := ex.History; len(hist) > 0 {
					hist = hist[max(0, len(hist)-8):] // the last eight, as the routes show
					stabilityBars(p, hist, 3, 16).Style(style.NoShrink(true)).Tooltip(fmt.Sprintf(i18n.T("最近 %d 次测速", "Last %d tests"), len(hist)))
				}
				// The delay big enough to read at a glance: it is what says
				// whether the exit is any good.
				if !n.tested {
					ui.Text(i18n.T("还没测速", "Not tested yet")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
				} else if n.timedOut {
					failTag(p, fmtDelay(ex), 13)
				} else {
					dv, unit, _ := strings.Cut(fmtDelay(ex), " ")
					col := delayColor(p, ex.Delay, ex.Tested)
					ui.Row().Style(style.Gap(2), style.Align(style.Baseline), style.NoShrink(true)).Children(func() {
						disp(ui.Text(dv), p).Style(style.FontSize(textTitle), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(col), style.NoWrap(true))
						ui.Text(unit).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(col), style.NoWrap(true))
					})
				}
			case n.rid != routes.Default && n.direct && n.mode != "direct":
				line(fmt.Sprintf(i18n.T("%s 的流量不经过节点，约占 %d%%。", "%s traffic uses no node, about %d%%."), n.name, n.share), p.ink2)
			case n.rid != routes.Default && n.nodes && n.mode != "direct":
				line(fmt.Sprintf(i18n.T("%s 现在没有能用的节点：换一个节点，或者改它的节点范围。", "%s has no node it can use now: pick another, or change its range of nodes."), n.name), p.signal)
			case n.defDirect && n.mode == "rule" && n.nodes:
				line(fmt.Sprintf(i18n.T("没命中规则的流量不经过节点，约占 %d%%。命中规则的流量仍走各自的节点。", "Traffic no rule matches uses no node, about %d%%. Traffic rules match still takes its own nodes."), n.defShare), p.ink2)
			case n.mode == "direct":
				line(i18n.T("不经过节点，直接从你的网络出去", "No node: straight out of your own network"), p.ink2)
			default:
				line(i18n.T("添加提供商后，这里显示正在用的节点", "Once you add a provider, the node in use shows here"), p.ink2)
				ui.ButtonBase().Key("add-provider").Style(style.NoShrink(true)).OnClick(func() { u.page.Set("providers") }).Children(func() {
					ui.Text(i18n.T("添加提供商 →", "Add provider →")).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.Underline(true), style.NoWrap(true))
				})
			}
		})
	})
	// Under it, on the board as open: the exit's address, the group's
	// share with the way to change its node, and what the exit lock
	// holds.
	ui.Show(func() bool { return now.Get().net != "" }, func() {
		net := func() string { return now.Get().net }
		ui.Text(func() string { return i18n.T("出口 IP ", "Exit IP ") + net() }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.Margin(4, 0, 0, 0), style.MaxLines(1), style.Ellipsis("…")).Tooltip(net)
	})
	ui.Row().Key("hero-share").Style(style.Gap(12), style.Margin(8, 0, 0, 0), style.Align(style.Center)).Children(func() {
		// Which group the hero shows is chosen here, where the board has
		// it beside the state.
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
			if expanded { // the board has it beside the state
				u.heroGroupMenu(p)
			}
			ui.Text(func() string { return heroShareWord(now.Get()) }).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.Shrink(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
		})
		type links struct {
			rid  string
			kind int // 1 改为走节点, 2 the node's buttons
		}
		ui.DynamicOn(func() links {
			n := now.Get()
			switch {
			case !n.nodes:
			case n.direct && n.mode == "rule" && !n.byConfig && n.choosesExit:
				return links{n.rid, 1}
			case expanded: // the nodes are right under it
			case !n.direct || n.choosesExit && !n.byConfig:
				return links{n.rid, 2}
			}
			return links{}
		}, func(l links) {
			switch l.kind {
			case 1:
				ui.ButtonBase().Key("use-node").Style(style.NoShrink(true)).OnClick(func() { u.setExitDirect(l.rid, false) }).Children(func() {
					ui.Text(i18n.T("改为走节点", "Use a node")).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.Underline(true), style.NoWrap(true))
				})
			case 2:
				u.heroNodeButtons(p, l.rid)
			}
		})
	})
	type lockLook struct {
		names string
		on    bool
	}
	ui.DynamicOn(func() lockLook {
		var locked []string
		for _, r := range u.snap.Get().Routes {
			if r.Locked {
				locked = append(locked, r.Name)
			}
		}
		return lockLook{strings.Join(locked, i18n.T("、", ", ")), now.Get().on}
	}, func(l lockLook) {
		if l.names == "" {
			return
		}
		say := i18n.T("走不了节点时断开，不改走直连", "cut off when no node can carry them, never sent direct")
		if !l.on {
			say = i18n.T("现在没有接管，这些分组的连接被拦下", "not taken over now, so their connections are refused")
		}
		ui.Row().Key("hero-lock").Style(style.Gap(6), style.Margin(6, 0, 0, 0), style.Align(style.Center)).Children(func() {
			ui.Icon(lockIcon).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(p.ink2))
			ui.RichText(func() {
				ui.Text(i18n.T("出口锁定", "Exit lock")).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink))
				ui.Text(" · "+l.names+i18n.T("：", ": ")+say).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
			}).
				Style(style.MaxLines(2), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		})
	})
}

// heroShareWord is how much of the traffic the hero's group carries.
func heroShareWord(n heroNow) string {
	switch {
	case n.mode == "global" && (n.rid == routes.Default || !n.locked):
		return i18n.T("全局模式：所有流量走这里", "Global mode: all traffic goes here")
	case n.mode == "direct":
		return i18n.T("直连模式：不经过节点", "Direct mode: no node")
	}
	return fmt.Sprintf(i18n.T("约占今日 %d%% 的流量", "about %d%% of today's traffic"), n.share)
}

// heroNodeButtons are 换节点, which opens 主控 at its nodes, and the
// group's strategy, which a menu changes in place.
func (u *UI) heroNodeButtons(p *pal, rid string) {
	ui.Row().Key("hero-node-btns").Style(style.Gap(8), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		btn(p, i18n.T("换节点", "Change node")).Key("hero-change").Style(style.NoShrink(true)).OnClick(func() {
			u.home.open("hero", "")
		})
		type strategy struct {
			shown  bool
			cur    string
			locked bool
		}
		ui.DynamicOn(func() strategy {
			if u.snap.Get().byConfig(rid) || !routes.ChoosesExit(rid) {
				return strategy{} // the config's own kind is its strategy
			}
			return strategy{true, u.policyType(rid), u.shownSettings().Routing.Locked(rid)}
		}, func(st strategy) {
			if !st.shown {
				return
			}
			label := st.cur
			for _, t := range policyTypes(rid) {
				if t[0] == st.cur {
					label = t[1]
				}
			}
			b := btnChevron(p, label, false).Key("hero-policy").Style(style.NoShrink(true)).Label(i18n.T("节点策略", "Node strategy")).Tooltip(i18n.T("节点策略", "Node strategy"))
			b.Menu(func(m *ui.Menu) {
				for _, t := range policyTypes(rid) {
					key := t[0]
					it := m.Item(t[1]).Radio(key == st.cur)
					if (key == "direct" || key == "follow") && st.locked && key != st.cur {
						it.Disabled(true)
					}
					it.OnClick(func() {
						if key == st.cur {
							return
						}
						u.setPolicyType(rid, key)
						// The first 顺序选择 is not applied yet (ui_routes_draft.go):
						// on to the group's nodes, where its list and 应用更改 are.
						if u.drafted(rid) {
							u.home.open("hero", "")
						}
					})
				}
			})
		})
	})
}

// heroRouteOn is the group the hero shows: on a phone, phoneHeroRoute;
// the desktop's is the one chosen, whatever the mode.
func (u *UI) heroRouteOn() string { return u.heroRouteFor(onPhone()) }

// heroRouteFor is heroRouteOn on a phone or not, for a binding, which
// runs where no view is being made.
func (u *UI) heroRouteFor(phone bool) string {
	if phone {
		return u.phoneHeroRoute()
	}
	return u.heroRoute()
}

// openHeroGroup opens the group the hero shows, where its node is chosen.
func (u *UI) openHeroGroup() {
	h := &u.home
	rid := u.heroRoute()
	if onPhone() { // the group a phone's controls show
		rid = u.phoneHeroRoute()
	}
	h.open("routes", rid)
}

// modeWords are the three modes, the one in use in ink, each in its own
// place, so that the eye finds them where they were.
func (u *UI) modeWords(p *pal, room float32) {
	size := float32(25)
	if room > 0 {
		for ; size > 17; size-- {
			w := float32(18 * 2)
			for _, m := range []string{"rule", "global", "direct"} {
				mw := ui.ShapeText(modeWord(m), style.Of(style.Font(p.font), style.FontSize(p.measureSize(size)), style.FontWeight(600)), 0).Width
				w += mw + round(size*.8) + round(size*.28) // its mark
			}
			if w <= room {
				break
			}
		}
	}
	ui.Row().Style(style.Wrap(true), style.GapX(18), style.GapY(4), style.Align(style.Baseline)).Children(func() {
		for _, m := range []string{"rule", "global", "direct"} {
			on := func() bool { return u.snap.Get().Mode == m }
			b := ui.ButtonBase().Key(m).OnClick(func() {
				if !ui.Untrack(on) {
					u.do(func() error { return u.app.setMode(m) })
				}
			})
			if p.brackets() {
				picked(b.Style(style.Padding(3, 8), style.Margin(-3, -8)), p, on)
			}
			type look struct {
				col  style.Color
				on   bool
				busy bool
			}
			b.Children(func() {
				ui.DynamicOn(func() look {
					l := look{col: p.faint, on: on()}
					if l.on {
						l.col, l.busy = p.ink, u.pending("mode")
					}
					return l
				}, func(l look) {
					// Each word, and its mark, flies to its card's title when
					// the cell opens.
					ui.Row().Style(style.Gap(round(size*.28)), style.Align(style.Center)).Children(func() {
						u.modeIcon(m, round(size*.8), l.col)
						u.share(modeWordMatch{m}, "mode:"+m, func() ui.Element {
							return shimmer(dispIn(ui.Text(modeWord(m)), p, l.col).Style(style.FontSize(size), style.FontWeight(600), style.TextColor(l.col), style.NoWrap(true)), l.busy, p)
						})
					})
				})
				ui.Show(on, func() {
					// The underline is one element that flies from word to word.
					ui.Box().Style(style.Height(3), style.Background(p.ink), style.Margin(4, 0, 0, 0), fly(modeMatch{}))
				}, func() {
					ui.Box().Style(style.Height(3), style.Margin(4, 0, 0, 0))
				})
			})
		}
	})
}

// heroHint is the one line under the modes: the first thing that needs
// doing, or else what the mode does.
func (u *UI) heroHint(p *pal, quiet bool) {
	now := u.heroNowOf(p, ui.Untrack(onPhone))
	warn := func(key, text string, col style.Color, busy bool, do func()) {
		ui.ButtonBase().Key(key).Style(style.AlignSelf(style.Start)).OnClick(do).Children(func() {
			shimmer(ui.Text(text).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(col), style.MaxLines(1), style.Ellipsis("…")).Tooltip(text), busy, p)
		})
	}
	type look struct {
		n      heroNow
		retake bool
	}
	ui.DynamicOn(func() look { return look{now.Get(), u.pending("retake")} }, func(l look) {
		n := l.n
		switch {
		case n.hijacked:
			text := i18n.T("有程序改掉了系统代理 · 重新接管 ›", "Another app changed the system proxy · Take it back ›")
			if l.retake {
				text = i18n.T("正在重新接管…", "Retaking…")
			}
			warn("retake", text, p.signal, l.retake, func() { u.issueAction("retake") })
			return
		case n.sysErr:
			ui.Text(i18n.T("接管失败 · ", "Takeover failed · ")+n.sysDetail).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.signal), style.MaxLines(1), style.Ellipsis("…")).Tooltip(n.sysDetail)
			return
		case !n.nodes && n.mode != "direct":
			warn("add-provider-hint", i18n.T("添加一个提供商的订阅，节点会出现在分组里 ›", "Add a provider's subscription and its nodes show up in the groups ›"), p.ink, false, func() { u.page.Set("providers") })
			return
		case n.lock:
			u.lockWord(p)
			return
		}
		note := map[string]string{
			"rule":   fmt.Sprintf(i18n.T("按 %[1]d 条规则分流；没命中的归「其他流量」。", "%d %s sort the traffic; what none matches is Other."), n.ruleCount, rulesWord(n.ruleCount)),
			"global": i18n.T("所有流量都走当前出口，规则暂不生效。", "All traffic goes through the current exit; rules are paused."),
			"direct": i18n.T("所有流量直接连接，不经过任何节点。", "All traffic connects directly, through no node."),
		}[n.mode]
		if n.mode == "rule" && n.imported {
			note = fmt.Sprintf(i18n.T("按「%[1]s」自带的 %[2]d 条规则分流。", "Split by the %[2]d rules of %[1]s."), n.impName, n.impRules)
		}
		if !n.on || quiet {
			return // the headline says it, or there is no room
		}
		ui.Text(note).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…")).Tooltip(note)
	})
}

// heroNormal is the hero's normal view, in a cell of box's size: made
// again as that changes (cellView).
func (u *UI) heroNormal(p *pal, box ui.Rect) {
	// With 开发者配置 folded the cell is taller than the grid's; what it
	// shows keeps the grid's height and size, at the top, so that folding
	// opens no gap in it and changes no size.
	var extra float32
	// Rounded as box is (cellView), or its foot moves by the fraction.
	if g := round(ui.Untrack(u.home.layout).heroH); g > 0 && g < box.H {
		box.H, extra = g, box.H-g
	}
	defer func() {
		// What it has under that: its route's last 90 seconds, as tall.
		if extra >= 60 {
			u.heroBars(p, extra)
		}
	}()
	pad(18).Style(style.Height(box.H), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			u.heroLogo(p, 15)
			u.heroState(p)
			ui.Spacer()
			u.heroSwitch(p)
		})
		u.heroBoardExit(p, box.W-52, box.H) // 52: its padding
		// Short, the cell keeps the hint only for what needs doing.
		ui.Column().Style(style.Margin(10, 0, 0, 0)).Children(func() {
			u.heroHint(p, box.H > 0 && box.H < 300 || p.largeText && box.H < 370)
		})
	})
}

// heroBars are the hero's route's download in the last 90 seconds, a
// second a bar in its color, in hh under what 主控 shows when 开发者配置 is
// folded and the cell is taller than the grid's.
func (u *UI) heroBars(p *pal, hh float32) {
	h := &u.home
	rid := func() string { return u.heroRouteFor(false) }
	top := float32(12) // off the buttons, which large words push lower
	if p.largeText {
		top = 24
	}
	ui.Column().Key("hero-bars").Style(style.Height(hh), style.NoShrink(true), style.Gap(8), style.Padding(top, paneX, 18, paneX)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			label := func() string {
				return fmt.Sprintf(i18n.T("%s · 最近 90 秒", "%s · last 90 seconds"), u.route(rid()).Name)
			}
			ui.Text(label).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			ui.Spacer()
			ui.Text(func() string { return u.routeRate(rid())() }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.ink2), style.NoWrap(true))
		})
		e := ui.Box().Style(style.Grow(1), style.Width(style.Fill))
		ui.Effect(func() {
			h.hist.Get()
			u.snap.Get()
			e.Repaint()
		})
		e.Draw(func(pt *ui.Painter, r ui.Rect) {
			const n = 90
			id := ui.Untrack(rid)
			hist := h.hist.Peek()
			if len(hist) > n {
				hist = hist[len(hist)-n:]
			}
			var peak int64
			for _, t := range hist {
				peak = max(peak, t.ByRoute[id])
			}
			// Nothing through it: a flat line, as 流量's.
			pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.hair, 0)
			if peak <= 0 {
				return
			}
			bw := r.W / n
			off := float32(n - len(hist))
			col := p.routeColor(id).Alpha(.85)
			for i, t := range hist {
				if v := t.ByRoute[id]; v > 0 {
					bh := r.H * float32(v) / float32(peak) / 1.05
					pt.Fill(ui.Rect{X: r.X + (off+float32(i))*bw + .5, Y: r.Y + r.H - bh, W: max(bw-1.2, .5), H: bh}, col, 0)
				}
			}
		})
	})
}

// heroBoardExit is the exit as the board shows it: the node's name big
// with its flag, where it is and who it comes from, how much traffic
// leaves through it, its delay big with the last tests, and the buttons
// that change it. room and h are the cell's, made again as they change.
func (u *UI) heroBoardExit(p *pal, room, h float32) {
	large := p.largeText
	narrow := large && room < 400
	now := u.heroNowOf(p, ui.Untrack(onPhone))
	// What doesn't fit gives way as the cell gets shorter: the note keeps
	// to one line, then the exit's IP goes, then the name gets smaller.
	noNet := h > 0 && h < 400
	oneNote := h > 0 && h < 420
	// Shorter still, the gaps close, the delay gets smaller and its tests
	// lose their label; then the note goes.
	tight := h > 0 && h < 300
	noNote := h > 0 && h < 250
	// As short as a phone on its side: the name, then one line with the
	// delay leading; the buttons are the open hero's, a press away.
	cramped := h > 0 && h < 200
	top := map[bool]float32{false: 14, true: 8}[tight]
	if large {
		top = 4
		tight = h > 0 && h < 380
		noNote = h > 0 && h < 315
	}
	// Keep the shared-element container stable across font-size / switching
	// changes so resizing or delay updates do not launch spurious flights.
	u.share(exitMatch{"default"}, "exit", func() ui.Element {
		return ui.Row().Style(style.Margin(top, 0, 0, 0), style.MinWidth(0)).Children(func() {
			ui.DynamicOn(func() heroExitLook {
				n := now.Get()
				fit := room
				if n.ok && p.pick != "" && room > 10 {
					fit -= 10 // the far padding of the box or block round the name
				}
				size, _ := p.heroSize(n.headline, fit, n.ok, heroBig, heroSmall)
				if n.ok && h > 0 && h < 340 {
					size, _ = p.heroSize(n.headline, fit, n.ok, heroShort, heroLeast)
				}
				if cramped && n.ok {
					size, _ = p.heroSize(n.headline, fit, n.ok, 28, heroLeast)
				}
				return heroExitLook{n.ok, n.flag, size, n.switching}
			}, func(l heroExitLook) {
				text := func(block bool) ui.Element { return heroExitText(p, now, l.size, l.switching, block) }
				ex := u.heroEx(ui.Untrack(now.Get))
				if l.ok && p.pick != "" {
					ui.Row().Style(style.Margin(-4, 0, -4, -10), style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)).Children(func() { heroBlock(p, ex, l.size, text) })
					return
				}
				if l.ok {
					flagged(p, ex, l.size, func() { text(false).Style(style.Shrink(1), style.MinWidth(0)) }).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
					return
				}
				text(false).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
			})
		})
	})

	say := func(text string, col style.Color) {
		ui.Text(text).Style(style.FontSize(textRow), style.TextColor(col))
	}
	ui.Box().Style(style.Margin(top-4, 0, 0, 0)).Children(func() {
		ui.DynamicOn(now.Get, func(n heroNow) {
			chosen := n.rid != routes.Default
			switch {
			case n.switching:
				shimmer(ui.Text(i18n.T("正在切换并测速…", "Switching and testing…")).Style(style.FontSize(textRow), style.TextColor(p.ink2)), true, p)
			case n.bad:
				say(i18n.T("网页流量没有经过 Bowel", "Web traffic isn't going through Bowel"), p.ink2)
			case !n.on: // the headline says it
			case n.ok:
				ex := u.heroEx(n)
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
						if cramped && n.tested && n.delay > 0 {
							ui.Text(fmtDelay(ex)).Style(style.FontSize(textRow), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(delayColor(p, ex.Delay, ex.Tested)), style.NoWrap(true), style.NoShrink(true))
							ui.Text("·").Style(style.FontSize(textRow), style.TextColor(p.ink2))
						}
						ui.Text(n.place).Style(style.FontSize(textRow), style.TextColor(p.ink2), style.NoWrap(true), style.NoShrink(true))
						locTag(p, n.src)
						lead := "· "
						if n.typ != "" && !narrow {
							lead += n.typ + " · "
						}
						ui.RichText(func() {
							ui.Text(lead+i18n.T("来自 ", "From ")).Style(style.FontSize(textRow), style.TextColor(p.ink2))
							ui.Text(n.provider).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink))
						}).
							Style(style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).Tooltip(n.provider)
					})
					if n.net != "" && !noNet {
						ui.Text(i18n.T("出口 IP ", "Exit IP ")+n.net).Style(style.FontSize(textBody), style.FontFeatures("tnum"), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…")).Tooltip(n.net)
					}
					note := fmt.Sprintf(i18n.T("没命中规则的流量从这里出去，约占 %d%%。", "Traffic no rule matches leaves through here, about %d%%."), n.defShare)
					if n.mode == "global" {
						note = i18n.T("全局模式下，所有流量都从这里出去。", "In global mode, all traffic leaves through here.")
					}
					if chosen {
						note = fmt.Sprintf(i18n.T("%s 的流量从这里出去，约占 %d%%。", "%s traffic leaves through here, about %d%%."), n.name, n.share)
						if n.mode == "global" && !n.locked {
							note = fmt.Sprintf(i18n.T("全局模式下 %s 的流量也走全局的出口，回到规则模式后才从这里出去。", "In global mode %s traffic takes the global exit too; back in rule mode it leaves through here."), n.name)
						}
					}
					if noNote {
						return
					}
					t := ui.Text(note).Style(style.FontSize(textRow), style.TextColor(p.ink2))
					if oneNote {
						t.Style(style.MaxLines(1), style.Ellipsis("…")).Tooltip(note)
					}
				})
			case chosen && n.direct && n.mode != "direct":
				say(fmt.Sprintf(i18n.T("%s 的流量不经过节点，约占 %d%%。", "%s traffic uses no node, about %d%%."), n.name, n.share), p.ink2)
			case chosen && n.nodes && n.mode != "direct":
				say(fmt.Sprintf(i18n.T("%s 现在没有能用的节点：换一个节点，或者改它的节点范围。", "%s has no node it can use now: pick another, or change its range of nodes."), n.name), p.signal)
			case n.defDirect && n.mode == "rule" && n.nodes:
				say(fmt.Sprintf(i18n.T("没命中规则的流量不经过节点，约占 %d%%。命中规则的流量仍走各自的节点。", "Traffic no rule matches uses no node, about %d%%. Traffic rules match still takes its own nodes."), n.defShare), p.ink2)
			case n.mode == "direct":
				say(i18n.T("直连模式：所有流量不经过任何节点，规则暂停。适合排查网络问题。", "Direct mode: no traffic goes through any node and rules are paused. Useful for troubleshooting the network."), p.ink2)
			default:
				say(i18n.T("添加一个提供商（订阅链接、节点链接或配置文件），节点就会出现在这里。现在所有流量都在直接连接。", "Add a provider (a subscription link, node link or config file) and its nodes show up here. For now all traffic connects directly."), p.ink2)
			}
		})
	})
	if cramped {
		return
	}
	ui.Spacer().Style(style.MinHeight(8))
	ui.DynamicOn(now.Get, func(n heroNow) {
		if !n.ok || !n.on {
			return
		}
		ex := u.heroEx(n)
		ui.Row().Style(style.Gap(18), style.Align(style.Baseline)).Children(func() {
			if !ex.Tested {
				ui.Text(i18n.T("还没测速", "Not tested yet")).Style(style.FontSize(textRow), style.FontWeight(500), style.TextColor(p.mute))
				return
			}
			ui.Row().Style(style.Align(style.Baseline), style.Gap(3)).Children(func() {
				d, dsize := fmt.Sprint(ex.Delay), map[bool]float32{false: 38, true: 30}[tight]
				if ex.Delay <= 0 {
					d, dsize = failWord(ex.Refused), 26
				}
				if n.timedOut {
					failTag(p, d, 20)
					return
				}
				disp(ui.Text(d), p).Style(style.FontSize(dsize), style.NoWrap(true), style.FontWeight(600), style.LetterSpacing(-1), style.FontFeatures("tnum"), style.TextColor(delayColor(p, ex.Delay, ex.Tested))).ContentTransition(morphText)
				if ex.Delay > 0 {
					ui.Text("ms").Style(style.FontSize(textRow), style.FontWeight(500), style.TextColor(p.mute))
				}
			})
			if len(ex.History) > 0 && tight {
				stabilityBars(p, ex.History, 5, 16).Tooltip(fmt.Sprintf(i18n.T("最近 %d 次测速", "Last %d tests"), len(ex.History)))
			} else if len(ex.History) > 0 {
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Textf(i18n.T("最近 %d 次测速", "Last %d tests"), len(ex.History)).Style(style.FontSize(textLabel), style.LetterSpacing(trackLabel), style.TextColor(p.mute), style.NoWrap(true))
					stabilityBars(p, ex.History, 5, 20)
				})
			}
		})
	})
	// Made again only as what they offer changes, not with each delay the
	// lines above them tell: a button there keeps the focus it has.
	type offer struct {
		rid, mode                             string
		ok, on, auto, imported, nodes, direct bool
		choosesExit, locked                   bool
	}
	ui.Row().Key("hero-node-btns").Style(style.Gap(10), style.Margin(top, 0, 0, 0)).Children(func() {
		ui.DynamicOn(func() offer {
			n := now.Get()
			return offer{n.rid, n.mode, n.ok, n.on, n.auto, n.byConfig, n.nodes, n.direct, n.choosesExit, n.locked}
		}, func(n offer) {
			rid, chosen := n.rid, n.rid != routes.Default
			change := func() { u.home.open("hero", "") }
			switch {
			case n.ok && n.on:
				button := func(label string, primary bool) ui.Element {
					b := pill(p, label, primary)
					if narrow {
						b.Style(style.Padding(0, 8))
					}
					return b
				}
				button(i18n.T("换节点", "Change node"), true).FocusStart(func() bool { return true }).OnClick(change)
				auto := i18n.T("自动选最快", "Auto-pick fastest")
				if narrow {
					auto = i18n.T("自动最快", "Fastest")
				}
				g := button(auto, false)
				if n.auto && !p.brackets() {
					g.Style(chosenBox(p))
				}
				picked(g, p, n.auto)
				g.OnClick(func() {
					if !n.auto {
						u.do(func() error { return u.app.selectNode(rid, "") })
					}
				})
				// A locked group never goes direct (exitChoice).
				if n.mode == "rule" && !n.imported && (!chosen || n.choosesExit && !n.locked) {
					button(i18n.T("直接连接", "Direct"), false).OnClick(func() { u.setExitDirect(rid, true) })
				}
			case !n.nodes && n.mode != "direct":
				pill(p, i18n.T("添加提供商", "Add provider"), true).OnClick(func() { u.page.Set("providers") })
			case n.direct && n.mode == "rule" && !n.imported && n.choosesExit:
				pill(p, i18n.T("改为走节点", "Use a node"), true).OnClick(func() { u.setExitDirect(rid, false) })
			case chosen && !n.direct && n.on && n.mode != "direct":
				pill(p, i18n.T("换节点", "Change node"), true).OnClick(change)
			}
		})
	})
}

// heroExpanded is 主控 open: the head as on the board, the modes, and
// the nodes of the group it shows, to pick from as in that group's own
// page. One paper from top to bottom: the head is not set apart.
func (u *UI) heroExpanded(p *pal, w float32) {
	if ui.Untrack(onPhone) {
		u.heroExpandedPhone(p, w)
		return
	}
	h := &u.home
	shut := func() { h.fold() }
	// A press on the head where nothing answers puts the cell back.
	head := ui.ButtonBase().Key("hero-head").Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start), style.NoShrink(true), style.Padding(space4, paneX, space2, paneX), style.Cursor(style.CursorDefault)).Role(ui.RoleGroup).OnClick(shut) // its × says how to close, to a screen reader
	head.Children(func() {
		ui.Row().Style(style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				u.heroHead(p, true, min(w-52-40, 640))
			})
			foldBtn(p, shut).Key("hero-close").Style(style.Margin(0, -8, 0, 12))
		})
		ui.Column().Style(style.Margin(14, 0, 0, 0)).Children(func() {
			kicker(p, i18n.T("模式", "Mode"))
			u.modeCards(p)
		})
	})
	heroExit = heroExitAt{} // nothing scrolls it away into a bar here
	ui.Column().Key("hero-nodes").Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
		// Made again for another group, and as a config's routing starts
		// or ends: groupPolicyTab is the config's group or the group's own.
		type shown struct {
			rid      string
			imported bool
		}
		ui.DynamicOn(func() shown { return shown{u.heroRouteFor(false), u.imported()} }, func(k shown) {
			u.groupPolicyTab(p, ui.Untrack(func() RouteView { return u.route(k.rid) }), w)
		})
	})
}

// heroExpandedPhone is 主控 opened on a phone: all of it scrolls, the head
// too, with what it takes over under the mode; the desktop's (heroExpanded)
// has those in 接管's own cell.
func (u *UI) heroExpandedPhone(p *pal, w float32) {
	h := &u.home
	shut := func() { h.fold() }
	// All of it scrolls, the head too, which is where the board had it; a
	// press on the head where nothing answers puts the cell back.
	sc := ui.ScrollView().Key("hero-scroll").Style(style.Grow(1), style.Basis(0), style.MinHeight(0))
	st := ui.NewScrollState()
	morph := u.heroExitMorph(sc, st.Y)
	u.hero.exitInBar = func() bool { return morph().k > 0 }
	sc.TrackScroll(st).Children(func() {
		head := ui.ButtonBase().Key("hero-head").Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Padding(18, 26, 14, 26), style.Background(p.paper), style.BorderColor(p.hair), style.Cursor(style.CursorDefault), style.BorderWidth(0, 0, 1, 0)).Role(ui.RoleGroup).OnClick(shut) // its × says how to close, to a screen reader
		head.Children(func() {
			ui.Row().Style(style.Align(style.Start)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)).Children(func() {
					u.heroHead(p, true, min(w-52-40, 640))
				})
				remoteSkips(iconBtn(p, "×", 18, i18n.T("收起", "Collapse"))).Key("hero-close").Style(style.Margin(-4, -6, 0, 12)).OnClick(shut)
			})
		})
		ui.Column().Style(style.Padding(16, 26, 18, 26), style.Align(style.Stretch)).Children(func() {
			kicker(p, i18n.T("模式", "Mode"))
			u.modeCards(p)
			ui.Box().Style(style.Height(22))
			kicker(p, i18n.T("接管范围", "What it takes over"))
			// A phone has no system proxy to set: taking over is its VPN,
			// and TUN is how that VPN carries the traffic.
			u.phoneVPNSection(p)
			ui.Box().Style(style.Height(14))
			u.tunCard(p)
			if !onMobile && !ui.Untrack(onPhone) {
				u.toolsSection(p)
				u.sourcesSection(p)
			}
		})
	})
	u.hero.exitInBar = nil
	u.heroBar(p, st.Y, morph, shut)
}

// heroExitAt is the expanded head's exit as last built, and its type size.
type heroExitAt struct {
	el   ui.Element
	size float32
}

var heroExit heroExitAt

// heroBarText is the size of the exit in the bar the head collapses to.
const heroBarText = 16

// heroMorph is the head's exit on its way into the bar: k from 0, where
// the head shows it, to 1, where the bar does; the exit's place in the
// cell then, its height and its type size.
type heroMorph struct {
	k       float32
	x, y, h float32
	size    float32
	ok      bool
}

// heroMorphSpan is how far the head scrolls while its exit goes into the
// bar.
const heroMorphSpan = 56

// heroExitMorph is where the head's exit is on its way to the bar as sc
// scrolls to y, as last laid out: the bar draws it there, and the head
// hides its own meanwhile (heroHead).
func (u *UI) heroExitMorph(sc ui.Element, y func() float32) func() heroMorph {
	return func() heroMorph {
		y := y()
		at := heroExit
		if at.el == (ui.Element{}) || at.size <= 0 {
			return heroMorph{}
		}
		b, v := at.el.LayoutBounds(), sc.LayoutBounds()
		if b.H <= 0 {
			return heroMorph{}
		}
		return heroMorph{k: min(max(y/heroMorphSpan, 0), 1), x: b.X - v.X, y: b.Y - v.Y, h: b.H, size: at.size, ok: true}
	}
}

// heroBar is the head collapsed: as the head scrolls away, a bar along the
// top with the exit, the mode, the switch and ×. The exit comes from the
// head, shrinking to the bar's size and going to its place, and the rest
// comes in with it, with the scrolling, not on a timer, so it follows the
// hand.
func (u *UI) heroBar(p *pal, y func() float32, m func() heroMorph, shut func()) {
	win := ui.Current().Size() // read in bindings: Current is the window's only while it builds
	k := func() float32 {
		if mm := m(); mm.ok {
			return mm.k
		}
		const from, span = 24, 56 // no exit measured: by the scroll alone
		return min(max((y()-from)/span, 0), 1)
	}
	ui.Show(func() bool { return k() > 0 }, func() {
		now := u.heroNowOf(p, true)
		ui.Box().Key("hero-bar-paper").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Height(50), style.Background(p.paper), style.BorderColor(p.hair), style.Opacity(func() float32 { return min(1, k()*2.5) }), style.BorderWidth(0, 0, 1, 0)).IgnoreInput(true)
		exit := func(size float32) {
			type look struct {
				ok   bool
				flag string
			}
			ui.DynamicOn(func() look { n := now.Get(); return look{n.ok, n.flag} }, func(l look) {
				text := func() {
					headline := func() string { return now.Get().headline }
					disp(ui.Text(headline), p).Style(style.FontSize(size), style.FontWeight(600), style.LetterSpacing(-.8*size/heroBig), style.TextColor(func() style.Color {
						n := now.Get()
						switch {
						case n.bad:
							return p.signal
						case !n.on:
							return p.mute
						}
						return p.ink
					}), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(headline)
				}
				if l.ok {
					flagged(p, u.heroEx(ui.Untrack(now.Get)), size, text).Style(style.Shrink(1), style.MinWidth(0))
					return
				}
				text()
			})
		}
		// The paper is whole early, so what scrolls under it doesn't show
		// through; the bar's own controls come once the exit is nearly there.
		rest := func() float32 {
			if mm := m(); mm.ok {
				return max(0, (mm.k-.8)/.2)
			}
			return k()
		}
		ui.Row().Key("hero-bar").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Height(50), style.Padding(0, 20, 0, 26), style.Gap(12), style.Align(style.Center), style.Opacity(rest)).
			IgnoreInput(func() bool { return k() < 1 }).Children(func() {
			ui.Show(func() bool { return m().ok }, func() {
				// Its room, kept while the copy below is on its way.
				ui.Box().Key("exit-room").Style(style.Width(func() float32 { return u.hero.barExitW.Get() }), style.Height(1), style.Shrink(1))
			}, func() {
				exit(heroBarText)
			})
			ui.Text(func() string { return modeWord(u.snap.Get().Mode) }).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
			ui.Spacer()
			u.takeoverSwitch(p, toggle).Key("bar-takeover")
			remoteSkips(iconBtn(p, "×", 18, i18n.T("收起", "Collapse"))).Key("bar-close").Style(style.Margin(0, -6, 0, 0)).OnClick(shut)
		})
		// The exit, at the head's size, scaled down to the bar's on the way.
		ui.Show(func() bool { return m().ok }, func() {
			lerp := func(a, b float32) float32 { return a + (b-a)*m().k }
			e := ui.Row().Key("hero-bar-exit").Style(style.Position(style.Absolute),
				style.Left(func() float32 { return lerp(m().x, 26) }),
				style.Top(func() float32 { mm := m(); return lerp(mm.y, (50-mm.h*heroBarText/mm.size)/2) }), // mm.y is where the scroll has it
				style.Align(style.Center), style.MaxWidth(func() float32 { return max(0, win.Get().Width*.5) }),
				style.Origin(0, 0), style.Scale(func() float32 { mm := m(); return 1 + (heroBarText/mm.size-1)*mm.k })).
				IgnoreInput(func() bool { return m().k < 1 })
			e.Children(func() {
				ui.DynamicOn(func() float32 { return m().size }, exit)
			})
			ew := e.Size()
			ui.Watch(func() float32 {
				if s := m().size; s > 0 {
					return ew.Get().Width * heroBarText / s
				}
				return 0
			}, func(w, _ float32) {
				if w > 0 {
					u.hero.barExitW.Set(w)
				}
			})
		})
	})
}

// modeCards are the three modes as cards side by side, one of them picked.
func (u *UI) modeCards(p *pal) {
	// A phone has no room for three side by side: one under the other.
	phone := ui.Untrack(onPhone)
	var cards ui.Element
	if phone {
		cards = ui.Column().Key("mode-cards")
	} else {
		cards = ui.Row().Key("mode-cards")
	}
	cards.Style(style.Gap(10), style.Margin(10, 0, 0, 0), style.Align(style.Stretch)).Children(func() {
		for _, m := range [][3]string{
			{"rule", i18n.T("规则", "Rule"), modeTip("rule")},
			{"global", i18n.T("全局", "Global"), modeTip("global")},
			{"direct", i18n.T("直连", "Direct"), modeTip("direct")},
		} {
			id := m[0]
			on := func() bool { return u.snap.Get().Mode == id }
			b := ui.ButtonBase().Key(id).Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start), style.Gap(6), style.Padding(12, 14), style.MinWidth(0), style.Radius(p.r(radiusCard)),
				style.BorderWidth(func() float32 {
					if on() {
						return 1.5
					}
					return 1
				}),
				style.BorderColor(func() style.Color {
					if on() {
						return p.ink
					}
					return p.hair
				}),
				style.Background(func() style.Color {
					if on() {
						return p.card
					}
					return style.Color{}
				}),
				colorsFade()).
				Label(m[1])
			if !phone {
				b.Style(style.Grow(1), style.Shrink(1), style.Basis(0))
			}
			b.OnClick(func() {
				if !ui.Untrack(on) {
					u.do(func() error { return u.app.setMode(id) })
				}
			})
			b.Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					type look struct{ on, busy bool }
					ui.DynamicOn(func() look { o := on(); return look{o, o && u.pending("mode")} }, func(l look) {
						col := p.mute
						if l.on {
							col = p.ink
						}
						u.modeIcon(id, 17, col)
						u.share(modeWordMatch{id}, "mode:"+id, func() ui.Element {
							return shimmer(disp(ui.Text(m[1]), p).Style(style.FontSize(textSection), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true)), l.busy, p)
						})
						if l.on {
							ui.Text(i18n.T("当前", "Current")).Style(style.FontSize(textLabel), style.TextColor(p.mute))
						}
					})
				})
				ui.Text(m[2]).Style(style.FontSize(textMeta), style.TextColor(p.mute))
			})
		}
	})
}

// vpnAskNote says what the VPN is and what the system asks the first time,
// each in its own words.
func vpnAskNote() string {
	if onIOS {
		return i18n.T("接管时，Bowel 建立一条 VPN，所有应用的流量都经过它分流；第一次接管时，iOS 会问是否允许 Bowel 添加 VPN 配置。",
			"Taking over, Bowel sets up a VPN that every app's traffic goes through and is routed by; the first time, iOS asks whether to let Bowel add VPN configurations.")
	}
	return i18n.T("接管时，Bowel 建立一条 VPN，所有应用的流量都经过它分流；第一次接管时，安卓会问是否允许 Bowel 建立 VPN 连接。",
		"Taking over, Bowel sets up a VPN that every app's traffic goes through and is routed by; the first time, Android asks whether to let Bowel set up a VPN connection.")
}

// phoneVPNSection is what taking over is on a phone: the system's VPN,
// which every app's traffic goes through, and whether it is up.
func (u *UI) phoneVPNSection(p *pal) {
	ui.Column().Key("vpn").Style(style.Gap(4), style.Padding(14, 0), style.BorderColor(p.hair2), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Baseline)).Children(func() {
			disp(ui.Text("VPN"), p).Style(style.FontSize(textSection), style.FontWeight(600), style.TextColor(p.ink))
			type look struct{ on, busy bool }
			ui.DynamicOn(func() look { return look{u.snap.Get().Takeover.On, u.pending("takeover")} }, func(l look) {
				word, col := i18n.T("未连接", "Not connected"), p.mute
				if l.on {
					word, col = i18n.T("已连接", "Connected"), p.good
				}
				shimmer(ui.Text(word).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(col)), l.busy, p)
			})
		})
		ui.Text(vpnAskNote()).
			Style(style.FontSize(textBody), style.LineHeight(leadText), style.TextColor(p.mute))
	})
}
