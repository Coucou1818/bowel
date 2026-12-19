package main

// 总控, the desktop's board and a tablet's. From the top down: where traffic leaves now
// (当前出口, the cell "hero") beside the lines on the map; what is chosen,
// the mode, whether and how bowel takes over, and the node of each group;
// and what is watched, the traffic, who uses it and what happened.
//
// A node and a strategy are chosen in the drawer (ui_node_drawer.go), which
// the hero and a group's row open. The hero shows 其他流量, or the group
// chosen in its menu or in 分组出口's table (homeUI.focus), and then the
// map and the last row show that group alone. What a group may choose from
// and the rules that send traffic to it are configured in 路由组.
//
// Phones and TVs have no 路由组 tab and keep the boards that open
// the groups in place (ui_home.go, ui_phone_home.go).

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// directRoute is the group of what connects directly, whose color stands
// for it everywhere.
const directRoute = "direct"

// controlCells are 总控's cells, in the order they are read.
var controlCells = [nCells]string{"hero", "map", "mode", "takeover", "groups", "traffic", "apps", "events"}

// controlOpens says whether 总控's cell id opens in place. The hero does
// where there is another group to show (exitOpens).
func controlOpens(id string) bool { return slices.Contains(controlCells[:], id) }

// controlHolds says whether things are chosen in 总控's cell id as it is,
// so that it is a region rather than one button.
func controlHolds(id string) bool {
	return id == "hero" || id == "mode" || id == "takeover" || id == "groups"
}

// openCell is a press on cell id, or a pinch: it opens in place, or leads
// to where its things are changed.
func (u *UI) openCell(id string) {
	switch {
	case wideWhole(id) && u.home.layout().wide: // squeezed, it comes back whole
		u.home.fold()
	case id == "routes" && u.hasRoutesTab():
		u.openRoutes("", "")
	case id == "hero" && u.hasRoutesTab() && !ui.Untrack(u.exitOpens):
		if ui.Untrack(func() bool { return u.flowPicks(u.snap.Get().Mode, u.heroRoute()) }) {
			u.openDrawer(ui.Untrack(u.heroRoute))
		}
	default:
		u.home.open(id, "")
	}
}

// layControl lays 总控 out at w×h with cell x open, "" for none:
//
//	[出口][线路      ]
//	[模式][接管][分组]
//	[流量][应用][事件]
//
// Upright, as a tablet held so has it, see controlTall and controlTallOpen.
// Where that is taller than the board, it scrolls, and the cells with x open
// are in what is seen at colY, where it was scrolled to.
func layControl(w, h float32, x string, colY float32, large bool) boardLayout {
	if !controlOpens(x) {
		x = ""
	}
	if w > 0 && w < controlUpright && h > w {
		l := boardLayout{w: w, h: h, ids: controlCells, control: true, column: true}
		l.contentH = max(h, controlTallH(large))
		normal := controlTall(w, l.contentH, large)
		final := normal
		if x != "" {
			final = controlTallOpen(w, h, x, large)
			l.contentH = colY + h
		}
		for i, id := range l.ids {
			l.final[i], l.normal[i] = final[id], normal[id]
			if x != "" {
				l.final[i].Y += colY
			}
		}
		return l
	}
	l := boardLayout{w: w, h: h, contentH: h, ids: controlCells, control: true}
	final, normal := controlBoxes(w, h, x, large), controlBoxes(w, h, "", large)
	for i, id := range l.ids {
		l.final[i], l.normal[i] = final[id], normal[id]
	}
	return l
}

// controlAt is the row and the column of each of 总控's cells; the map
// takes the second and the third column.
var controlAt = map[string][2]int{
	"hero": {0, 0}, "map": {0, 1},
	"mode": {1, 0}, "takeover": {1, 1}, "groups": {1, 2},
	"traffic": {2, 0}, "apps": {2, 1}, "events": {2, 2},
}

// controlUpright is the width under which an upright board is laid out in
// two columns (controlTall): three of them would be too narrow to read.
const controlUpright = 900

// controlTallH is the least height controlTall's cells show all they have
// in; a lower board scrolls.
func controlTallH(large bool) float32 {
	if large {
		return 900
	}
	return 790
}

// controlTall are 总控's cells on an upright board w×h:
//
//	[出口      ]
//	[线路      ]
//	[模式][接管]
//	[分组][流量]
//	[应用][事件]
//
// 出口 is a band, its words beside its buttons (exitNormal), and the map
// has what the others leave.
func controlTall(w, h float32, large bool) map[string]ui.Rect {
	const gaps = 4
	hh := h - gaps
	row := min(round(hh*.18), 220) // the three rows of two
	hero := exitBandH
	if large {
		hero = exitBandLarge
	}
	map_ := hh - 3*row - hero
	left := round((w - 1) / 2)
	right := ui.Rect{X: left + 1, W: w - left - 1, H: row}
	out := map[string]ui.Rect{
		"hero": {W: w, H: hero},
		"map":  {Y: hero + 1, W: w, H: map_},
	}
	y := hero + map_ + 2
	for _, r := range [][2]string{{"mode", "takeover"}, {"groups", "traffic"}, {"apps", "events"}} {
		out[r[0]] = ui.Rect{Y: y, W: left, H: row}
		right.Y = y
		out[r[1]] = right
		y += row + 1
	}
	return out
}

// exitBandH is the height of 当前出口 as a band, its words at the left and
// its delay and buttons, exitSideW wide, at the right; exitBandLarge with
// large text.
const (
	exitBandH     float32 = 168
	exitBandLarge float32 = 200
	exitSideW     float32 = 256
)

// controlTallOpen are controlTall's cells with x open, as wide as the board;
// the others stay in sight, the choices and the watched three to a strip:
//
//	[出口][线路]
//	[模式][接管][分组]  over x where they come before it
//	[x              ]
//	[流量][应用][事件]
//
// The map open has 出口 in a strip over it, and the rest under it; 出口 open
// is at the top, the map under it.
func controlTallOpen(w, h float32, x string, large bool) map[string]ui.Rect {
	strip, top := float32(78), float32(132)
	if large {
		strip, top = 92, 156
	}
	out := map[string]ui.Rect{}
	y := float32(0)
	row := func(ids []string, rh float32) {
		n := float32(len(ids))
		cw, cx := round((w-n+1)/n), float32(0)
		for i, id := range ids {
			r := ui.Rect{X: cx, Y: y, W: cw, H: rh}
			if i == len(ids)-1 {
				r.W = w - cx
			}
			out[id] = r
			cx += cw + 1
		}
		y += rh + 1
	}
	if x == "map" {
		row([]string{"hero"}, strip)
		row([]string{"map"}, h-3*strip-3)
		row(controlCells[2:5], strip)
		row(controlCells[5:], strip)
		return out
	}
	if x == "hero" {
		row([]string{"hero"}, h-top-2*strip-3)
		row([]string{"map"}, top)
		row(controlCells[2:5], strip)
		row(controlCells[5:], strip)
		return out
	}
	var rest []string
	for _, id := range controlCells[2:] {
		if id != x {
			rest = append(rest, id)
		}
	}
	// Three of the five on one side and two on the other, or all under the
	// first two and over the last: the order stays, and x near its place.
	at := slices.Index(controlCells[:], x) - 2
	var over, under [][]string
	switch at {
	case 0, 1:
		under = [][]string{rest[:3], rest[3:]}
	case 2:
		over, under = [][]string{rest[:2]}, [][]string{rest[2:]}
	case 3, 4:
		over, under = [][]string{rest[:3]}, [][]string{rest[3:]}
	default:
		over = [][]string{rest[:3], rest[3:]}
	}
	row([]string{"hero", "map"}, top)
	for _, r := range over {
		row(r, strip)
	}
	row([]string{x}, h-top-2*strip-3)
	for _, r := range under {
		row(r, strip)
	}
	return out
}

// controlBoxes are 总控's cells at w×h with x open. An open cell leaves the
// others strips and columns of a fixed size, so that it gets all a larger
// window gives.
func controlBoxes(w, h float32, x string, large bool) map[string]ui.Rect {
	strip, top, col := float32(78), float32(150), float32(190)
	if large {
		strip, top, col = 92, 172, 212
	}
	if h < 620 { // a tablet's on its side: the open cell needs the room more
		top -= 30
	}
	ww, hh := w-2, h-2 // without the lines between the cells
	cols := [3]float32{round(ww * 400 / 1060), round(ww * 330 / 1060)}
	// The middle row, of words to choose from, grows less than the others.
	mid := min(round(hh*196/708), 236)
	if large {
		mid = min(round(hh*.29), 268)
	}
	rows := [3]float32{round((hh - mid) * 300 / 512), mid}
	if at, ok := controlAt[x]; ok {
		if x == "map" {
			cols = [3]float32{col, round((ww - col) / 2)}
			rows = [3]float32{hh - 2*strip, strip}
		} else {
			for i := range cols {
				cols[i] = col
			}
			cols[at[1]] = ww - 2*col
			// The row over the open one keeps the headline and the map.
			rows = [3]float32{top, strip, strip}
			rows[at[0]] = hh - top - strip
		}
	}
	cols[2] = ww - cols[0] - cols[1]
	rows[2] = hh - rows[0] - rows[1]
	xs := [3]float32{0, cols[0] + 1, cols[0] + cols[1] + 2}
	ys := [3]float32{0, rows[0] + 1, rows[0] + rows[1] + 2}
	out := map[string]ui.Rect{}
	for id, at := range controlAt {
		r := ui.Rect{X: xs[at[1]], Y: ys[at[0]], W: cols[at[1]], H: rows[at[0]]}
		if id == "map" {
			r.W = w - r.X
		}
		out[id] = r
	}
	return out
}

// focused is the group 总控 shows alone, "" for all. Only rule mode tells
// the groups apart. Read in a binding, it follows the choice and the mode.
func (u *UI) focused() string {
	id := u.home.focus.Get()
	if id == "" || !u.hasRoutesTab() {
		return ""
	}
	sn := u.snap.Get()
	if sn.Mode != "rule" || !slices.ContainsFunc(sn.Routes, func(r RouteView) bool { return r.ID == id }) {
		return ""
	}
	return id
}

// focusOn shows group rid alone, or all of them again if it is the one shown.
func (u *UI) focusOn(rid string) {
	if ui.Untrack(u.focused) == rid {
		rid = ""
	}
	u.home.focus.Set(rid)
}

// watchRoute shows group rid alone on 总控, from another page.
func (u *UI) watchRoute(rid string) {
	u.home.fold()
	u.home.focus.Set(rid)
	u.page.Set("home")
}

// carried is what goes through group rid now; "" is everything.
type carried struct {
	down, up, today int64
	conns, failed   int
	apps            []AppRate
}

// flowOf is what goes through group rid in tick t, "" for everything. In
// the global and the direct mode 其他流量 stands for all that is not a
// locked group's, which the core does not tell by group.
func (u *UI) flowOf(t Tick, rid string) carried {
	sn := u.snap.Get()
	all := carried{down: t.Down, up: t.Up, today: t.TodayDown, conns: t.Active, failed: t.Failed, apps: t.Apps}
	switch {
	case rid == "":
		return all
	case rid == routes.Default && sn.Mode != "rule":
		for _, r := range sn.Routes {
			if r.Locked {
				rt := t.Routes[r.ID]
				all.down, all.up, all.conns = all.down-t.ByRoute[r.ID], all.up-rt.Up, all.conns-rt.Conns
			}
		}
		all.down, all.up, all.conns = max(0, all.down), max(0, all.up), max(0, all.conns)
		return all
	}
	rt := t.Routes[rid]
	return carried{down: t.ByRoute[rid], up: rt.Up, today: int64(float64(t.TodayDown) * u.route(rid).Share), conns: rt.Conns, failed: rt.Failed, apps: rt.Apps}
}

// shownFlow is flowOf the group shown alone, or everything.
func (u *UI) shownFlow() carried { return u.flowOf(u.tick.Get(), u.focused()) }

// controlView is view v of 总控's cell id, at box's size. The map has a way
// of its own (cell).
func (u *UI) controlView(p *pal, id, v string, box ui.Rect) {
	switch id {
	case "hero":
		switch v {
		case "normal":
			if u.home.layout().wide {
				u.exitWide(p, box)
				return
			}
			u.exitNormal(p, box)
		case "expanded":
			u.exitExpanded(p, box)
		default:
			u.exitCompact(p, variant(box))
		}
	case "mode":
		switch v {
		case "normal":
			u.modeNormal(p, box)
		case "expanded":
			u.modeExpanded(p)
		default:
			u.modeCompact(p, variant(box))
		}
	case "takeover":
		switch v {
		case "normal":
			u.takeNormal(p, box)
		case "expanded":
			u.takeExpanded(p)
		default:
			u.takeCompact(p, variant(box))
		}
	case "groups":
		switch v {
		case "normal":
			if u.home.layout().wide {
				u.groupsTable(p, box, true)
				return
			}
			u.groupsNormal(p, box)
		case "expanded":
			u.groupsExpanded(p, box)
		default:
			u.groupsCompact(p, variant(box), box.H)
		}
	case "traffic":
		if v == "expanded" {
			u.trafficExpanded(p, box.W)
			return
		}
		u.trafficWatch(p, box)
	case "apps":
		switch v {
		case "normal":
			if u.home.layout().wide {
				u.appsWide(p, box)
				return
			}
			u.appsWatch(p, box)
		case "expanded":
			u.appsWatchOpen(p)
		default:
			u.appsWatchCompact(p, variant(box), box)
		}
	case "events":
		switch v {
		case "normal":
			if u.home.layout().wide {
				u.notesWide(p, box)
				return
			}
			u.notesWatch(p, box)
		case "expanded":
			u.notesOpen(p)
		default:
			u.notesCompact(p, variant(box), box)
		}
	}
}

// ---- 当前出口 ----

// policyShort is how group r chooses its exit, in a word for a list.
func (u *UI) policyShort(r RouteView) string {
	switch {
	case r.Reject:
		return i18n.T("拒绝", "Block")
	case u.snap.Get().byConfig(r.ID):
		if r.Direct {
			return i18n.T("直连", "Direct")
		}
		if !u.importedChooses(r.ID) {
			if r.SmartAuto {
				return i18n.T("智能", "Smart")
			}
			return i18n.T("自动", "Auto") // url-test, fallback, load-balance
		}
		return i18n.T("选定", "Chosen")
	case !routes.ChoosesExit(r.ID):
		return i18n.T("直连", "Direct")
	}
	switch u.policyType(r.ID) {
	case routes.ModeFixed:
		return i18n.T("选定", "Chosen")
	case routes.ModeOrder:
		return i18n.T("顺序", "Order")
	case "follow":
		return i18n.T("跟随", "Follow")
	case "direct":
		return i18n.T("直连", "Direct")
	}
	return i18n.T("自动", "Auto")
}

// importedChooses says whether route rid is an imported config's group whose
// member is chosen by hand.
func (u *UI) importedChooses(rid string) bool {
	im := u.snap.Get().config()
	return im != nil && slices.ContainsFunc(im.Groups, func(g GroupView) bool { return g.Route == rid && g.Selectable })
}

// policyLong is the strategy's whole name (policyTypes).
func (u *UI) policyLong(r RouteView) string {
	if r.Reject || u.snap.Get().byConfig(r.ID) || !routes.ChoosesExit(r.ID) {
		if r.Reject {
			return i18n.T("拒绝连接", "Block connections")
		}
		if r.Direct {
			return i18n.T("直接连接", "Direct")
		}
		return u.policyShort(r)
	}
	cur := u.policyType(r.ID)
	for _, t := range policyTypes(r.ID) {
		if t[0] == cur {
			return t[1]
		}
	}
	return policyTypes(r.ID)[0][1]
}

// picks says whether group r's node or strategy is chosen in the drawer.
func (u *UI) picks(r RouteView) bool {
	if u.snap.Get().byConfig(r.ID) {
		return !r.Direct
	}
	return routes.ChoosesExit(r.ID)
}

// exitNormal is 当前出口 on the board: the node traffic leaves by, large,
// where it is, what goes through it, how fast it answers, and what changes
// it.
func (u *UI) exitNormal(p *pal, box ui.Rect) {
	now := u.heroNowOf(p, false)
	room := box.W - 2*paneX
	band := box.H <= exitBandLarge && box.W >= 560
	if band {
		room -= exitSideW + space5
	}
	type look struct {
		heroExitLook
		pick bool
	}
	big, small := float32(41), float32(22)
	low := box.H < 285 && !band
	tight := func(a, b float32) float32 {
		if low {
			return a
		}
		return b
	}
	if low {
		big = 34
	}
	words := func() {
		u.exitHead(p)
		// The whole line, the flag, and the name, opens the cell, or the
		// drawer where there is no other group to show.
		wide := u.home.layout().wide // its nodes are under it
		leads := func() bool { return !wide && u.exitOpens() || !wide && u.flowPicks(now.Get().mode, now.Get().rid) }
		line := ui.ButtonBase().Key("flow-node").Group().Style(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Baseline), s.Margin(tight(8, 14), -8, 0, -8), s.Padding(2, 8), s.Radius(p.r(radiusBox)), s.MinWidth(0),
			s.When(leads, s.Hover(s.Background(p.hover)), s.Pressed(s.Background(p.hair2))),
			s.Cursor(s.CursorPointer)).
			Label(func() string { return now.Get().headline }).Tooltip(func() string {
			if u.exitOpens() {
				return i18n.T("选择要显示的分组", "Choose the group to show")
			}
			return i18n.T("换节点", "Change node")
		}).Disabled(func() bool { return !leads() }).DimDisabled(false).OnClick(func() { u.openCell("hero") })
		line.Children(func() {
			u.share(exitMatch{"default"}, "exit", func() ui.Element {
				return ui.Row().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					ui.DynamicOn(func() look {
						n := now.Get()
						fit := room - 4
						if n.ok && p.pick != "" {
							fit -= 10
						}
						size := big
						for ; size > small; size-- {
							w := p.dispWidth(n.headline, size, 600)
							if n.ok { // as flagged lays it out
								w += round(size*.8) + round(size*.34)
							}
							if w <= fit {
								break
							}
						}
						return look{heroExitLook{n.ok && !n.hijacked, n.flag, size, n.switching}, u.flowPicks(n.mode, n.rid)}
					}, func(l look) {
						text := func(block bool) ui.Element {
							return heroExitText(p, now, l.size, l.switching, block).Style(s.Shrink(1), s.MinWidth(0))
						}
						ex := u.heroEx(ui.Untrack(now.Get))
						switch {
						case l.ok && p.pick != "":
							heroBlock(p, ex, l.size, text)
						case l.ok:
							flagged(p, ex, l.size, func() { text(false) }).Style(s.Shrink(1), s.MinWidth(0))
						default:
							text(false)
						}
					})
				})
			})
		})
		u.flowDeck(p, now)
		ui.Text(u.flowSay).Key("exit-flow").Style(s.FontSize(textBody), s.FontFeatures("tnum"), s.TextColor(p.mute), s.SingleLine(true), s.Margin(3, 0, 0, 0), s.MinHeight(17)).Tooltip(u.flowSay)
	}
	acts := func() {
		u.exitDelay(p, now, tight(26, 34))
		btns := ui.Row()
		if band {
			hangs(btns, p, false, true)
		}
		btns.Key("flow-btns").Style(s.Gap(8), s.MarginTop(tight(10, 16)), s.Align(s.Center), s.MinHeight(ctlM), s.NoShrink(true)).Children(func() {
			ui.DynamicOn(func() flowHeadLook {
				n := now.Get()
				r := u.route(n.rid)
				return flowHeadLook{n.rid, n.mode, n.nodes, u.snap.Get().byConfig(n.rid), u.picks(r), u.policyLong(r)}
			}, func(l flowHeadLook) { u.flowButtons(p, l) })
		})
	}
	if band {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(18, paneX), s.Gap(space5), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)).Children(words)
			ui.Column().Key("exit-side").Style(s.MinWidth(0), s.NoShrink(true), s.MaxWidth(exitSideW), s.Align(s.End), s.Justify(s.End)).Children(acts)
		})
		return
	}
	pad(16).Style(s.Padding(tight(14, 18), paneX, tight(14, 20), paneX)).Children(func() {
		words()
		ui.Spacer()
		acts()
	})
}

// flowHeadLook is what the hero's buttons are made by.
type flowHeadLook struct {
	rid, mode              string
	nodes, imported, picks bool
	label                  string
}

// exitLabel is whose exit the hero shows.
func (u *UI) exitLabel() string {
	switch {
	case u.snap.Get().Mode == "rule":
		return u.heroLabel(u.heroRoute())
	case u.anyLocked():
		return i18n.T("其余流量的出口", "Exit for the rest of the traffic")
	}
	return i18n.T("全部流量的出口", "Exit for all traffic")
}

// exitHead is the hero's title; where another group can be shown, with the
// mark of a cell that opens.
func (u *UI) exitHead(p *pal) {
	type look struct {
		label, rid string
		opens      bool
	}
	ui.Row().Key("exit-head").Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0), s.MinHeight(18), s.NoShrink(true)).Children(func() {
		ui.DynamicOn(func() look { return look{u.exitLabel(), u.focused(), u.exitOpens()} }, func(l look) {
			if l.rid != "" {
				swatch(p.routeColor(l.rid), 8).Style(s.NoShrink(true))
			}
			if l.opens && !u.home.layout().wide {
				boardKicker(p, "exit", l.label, false)
				return
			}
			cellKicker(p, "exit", l.label).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		})
	})
}

// exitOpens says whether 当前出口 opens: there is a group to choose. Only
// the rule mode tells them apart.
func (u *UI) exitOpens() bool {
	return u.hasRoutesTab() && u.snap.Get().Mode == "rule" && len(u.heroChoices()) > 1
}

// exitExpanded is 当前出口 open: the groups it can show, each with its node.
// A press on one shows it, on the whole board, and puts the cell back; its
// button changes its node, the cell staying open.
func (u *UI) exitExpanded(p *pal, box ui.Rect) {
	u.detailHead(p, "exit", i18n.T("当前出口", "Exit now"), func() {
		detailTitle(p, i18n.T("选择要显示的分组", "Choose the group to show"))
	}, nil)
	rows := func() []routeRowItem {
		all := u.routeRows(p, box.W-2*paneX, 0, true, false)
		var out []routeRowItem
		for _, r := range u.heroChoices() {
			if i := slices.IndexFunc(all, func(it routeRowItem) bool { return it.rid == r.ID }); i >= 0 {
				out = append(out, all[i])
			}
		}
		return out
	}
	ui.ScrollView().Key("exit-groups").Style(s.Grow(1), s.Basis(0), s.MinHeight(0)).Role(ui.RoleRadioGroup).Label(i18n.T("选择要显示的分组", "Choose the group to show")).Children(func() {
		ui.ForStore(rows, func(r routeRowItem) string { return r.rid }, func(rs *ui.Store[routeRowItem]) { u.exitChoice(p, rs, box.W) })
	})
	ui.Row().Style(s.Padding(10, paneX, 14, paneX), s.NoShrink(true)).Children(func() {
		ui.Text(i18n.T("线路、流量、应用和事件也只显示所选分组；选「其他流量」显示全部", "Lines, traffic, apps and events show that group alone too; Other traffic shows everything")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.MaxLines(2), s.Shrink(1), s.MinWidth(0))
	})
}

// exitChoice is a group to show, in 当前出口 open.
func (u *UI) exitChoice(p *pal, rs *ui.Store[routeRowItem], w float32) {
	rid := rs.Peek().rid
	on := func() bool { return u.heroRoute() == rid }
	show := func() {
		if rid == routes.Default { // the hero as it is, beside everything
			u.home.focus.Set("")
		} else {
			u.home.focus.Set(rid)
		}
		u.home.fold()
	}
	chosen := p.card
	if flat(p) {
		chosen = focusFill(p)
	}
	ui.Row().Key(rid).Style(s.Gap(12), s.MinHeight(56), s.NoShrink(true), s.Align(s.Center), s.Padding(0, paneX), s.BorderColor(p.hair2), ruleB(p), s.When(on, s.Background(chosen))).Children(func() {
		ui.Show(on, func() {
			ui.Box().Key("on").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(3), s.Background(p.routeColor(rid))).IgnoreInput(true)
		})
		u.rowSeen(rs)
		ui.ButtonBase().Key("show").Style(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center), s.Justify(s.Start), s.Height(s.Fill), s.MinHeight(55), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)).
			Role(ui.RoleRadio).Checked(on).Label(func() string { return rs.Get().name }).OnClick(show).Children(func() {
			swatch(p.routeColor(rid), 8).Style(s.NoShrink(true))
			ui.Column().Style(s.Gap(2), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.Text(func() string { return rs.Get().name }).Style(s.FontSize(textRow), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
					ui.Show(func() bool { return rs.Get().locked }, func() { lockMark(p, func() RouteView { return u.route(rid) }, 11) })
				})
				ui.Text(func() string { return u.policyLong(u.route(rid)) }).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true))
			})
			type exit struct {
				has  bool
				flag string
			}
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(func() {
				ui.DynamicOn(func() exit { r := rs.Get(); return exit{r.hasNode, nodeFlag(r.node)} }, func(e exit) {
					text := func() {
						ui.Text(func() string { return rs.Get().exit }).Style(s.FontSize(textBody), s.TextColor(p.ink), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
					}
					if e.has {
						flagged(p, rs.Peek().node, 13.5, text).Style(s.Shrink(1), s.MinWidth(0))
						return
					}
					text()
				})
			})
			ui.Row().Style(s.Width(flowDelayW), s.NoShrink(true), s.Justify(s.End)).Children(func() {
				type delay struct{ ok, bad bool }
				ui.DynamicOn(func() delay {
					r := rs.Get()
					return delay{r.hasNode, r.hasNode && r.node.Tested && r.node.Delay <= 0}
				}, func(d delay) {
					switch {
					case d.bad:
						failedDelay(p, rs.Peek().node, 11)
					case d.ok:
						ui.Text(func() string { return rs.Get().delay }).Style(s.FontSize(textMeta), s.FontWeight(600), s.FontFeatures("tnum"), s.NoWrap(true),
							s.TextColor(func() s.Color { n := rs.Get().node; return delayColor(p, n.Delay, n.Tested) }))
					default:
						ui.Text("—").Style(s.FontSize(textMeta), s.TextColor(p.mute))
					}
				})
			})
			if w >= 560 { // what goes through it, where there is room
				ui.Text(func() string {
					if d := u.flowOf(u.tick.Get(), rid).down; d > 0 {
						return fmtRate(d)
					}
					return "—"
				}).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.ink2), s.Width(flowRateW), s.NoShrink(true), s.NoWrap(true), s.TextAlign(s.End))
			}
		})
		ui.Show(func() bool { return u.flowPicks(u.snap.Get().Mode, rid) }, func() {
			pill(p, i18n.T("换节点", "Change node"), false).Key("change").Style(s.NoShrink(true)).OnClick(func() { u.openDrawer(rid) })
		})
	})
}

// exitDelay is how fast the node answers, large, its last tests, and the
// address it leaves by.
func (u *UI) exitDelay(p *pal, now *ui.Memo[heroNow], size float32) {
	type delay struct {
		ok, tested, timedOut bool
		ms                   int
		hist                 string
		ip                   string
	}
	ui.DynamicOn(func() delay {
		n := now.Get()
		d := delay{n.ok && n.on && !n.hijacked, n.tested, n.timedOut, n.delay, n.hist, ""}
		if d.ok {
			d.ip = u.heroEx(n).Where.IP
		}
		return d
	}, func(d delay) {
		if !d.ok {
			return
		}
		ex := u.heroEx(ui.Untrack(now.Get))
		ui.Row().Key("exit-delay").Style(s.Gap(14), s.Align(s.End), s.NoShrink(true), s.MinHeight(size)).Children(func() {
			switch {
			case !d.tested:
				ui.Text(i18n.T("未测速", "Not tested")).Style(s.FontSize(textSection), s.TextColor(p.mute), s.NoWrap(true), s.NoShrink(true))
			case d.timedOut || d.ms <= 0:
				failedDelay(p, ex, 17)
			default:
				col := delayColor(p, ex.Delay, ex.Tested)
				ui.Row().Style(s.Gap(5), s.Align(s.Baseline), s.NoShrink(true)).Children(func() {
					disp(ui.Text(itoa(d.ms)), p).Style(s.FontSize(size), s.LineHeight(1), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(col), s.NoWrap(true)).ContentTransition(morphText)
					ui.Text("ms").Style(s.FontSize(textRow), s.FontWeight(600), s.TextColor(col))
				})
			}
			if hist := ex.History; len(hist) > 0 {
				hist = hist[max(0, len(hist)-10):]
				stabilityBars(p, hist, 5, 16).Style(s.NoShrink(true), s.Margin(0, 0, 4, 0)).Tooltip(fmt.Sprintf(i18n.T("最近 %d 次测速", "Last %d tests"), len(hist)))
			}
			if d.ip != "" {
				ui.Spacer()
				ui.Text(d.ip).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Margin(0, 0, 2, 0)).Tooltip(i18n.T("出口 IP ", "Exit IP ") + exitNet(ex.Where))
			}
		})
	})
}

// flowPicks says whether, in mode, group rid's node can be changed from the
// hero.
func (u *UI) flowPicks(mode, rid string) bool {
	return mode != "direct" && len(u.snap.Get().Nodes) > 0 && (mode == "global" || u.picks(u.route(rid)))
}

// flowWho is whose exit the headline is.
func (u *UI) flowWho() string {
	if u.snap.Get().Mode == "rule" {
		return u.route(u.heroRoute()).Name
	}
	if u.anyLocked() {
		return i18n.T("其余流量", "The rest of the traffic")
	}
	return i18n.T("全部流量", "All traffic")
}

// flowSay is what goes through the group shown now.
func (u *UI) flowSay() string {
	sn := u.snap.Get()
	if !sn.Takeover.On && u.tick.Get().Active == 0 {
		return ""
	}
	rid := u.heroRoute()
	r := u.route(rid)
	if r.Reject && sn.Mode == "rule" {
		return fmt.Sprintf(i18n.T("今日拦截 %d 次", "Blocked %d× today"), u.tick.Get().Blocked)
	}
	f := u.flowOf(u.tick.Get(), rid)
	say := fmtRate(f.down) + " · " + fmt.Sprintf(i18n.T("%d 个连接", "%d connections"), f.conns)
	if sn.Mode == "rule" {
		say += " · " + fmt.Sprintf(i18n.T("今日 %d%%", "%d%% of today"), sharePct(r.Share))
	}
	return say
}

// flowDeck is the line under the headline: where the node is and what it
// is, or what there is to say instead.
func (u *UI) flowDeck(p *pal, now *ui.Memo[heroNow]) {
	ui.Row().Key("flow-deck").Style(s.Gap(8), s.Margin(4, 0, 0, 0), s.Align(s.Center), s.MinWidth(0), s.MinHeight(17)).Children(func() {
		say := func(text string, col s.Color) ui.Element {
			return ui.Text(text).Style(s.FontSize(textBody), s.TextColor(col), s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0)).Tooltip(text)
		}
		addr := func(l Located) {
			if l.IP == "" {
				return
			}
			ui.Spacer()
			ui.Text(l.IP).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute), s.SingleLine(true), s.MaxWidth(150), s.NoShrink(true)).Tooltip(i18n.T("出口 IP ", "Exit IP ") + exitNet(l))
		}
		type look struct {
			n       heroNow
			you     string
			blocked int
		}
		ui.DynamicOn(func() look {
			l := look{n: now.Get()}
			if y := u.snap.Get().You; y != nil {
				l.you = fmt.Sprint(y.Place, exitNet(*y))
			}
			if u.route(l.n.rid).Reject {
				l.blocked = u.tick.Get().Blocked
			}
			return l
		}, func(l look) {
			n := l.n
			r := u.routeNow(n.rid)
			direct := func() {
				word := i18n.T("不经过节点", "No node")
				you := u.snap.Peek().You
				if you == nil {
					say(word, p.ink2)
					return
				}
				if you.Org != "" {
					word = you.Org + " · " + word
				}
				if you.Place != nil {
					word = placeName(NodeView{Where: *you}) + " · " + word
				}
				say(word, p.ink2)
				addr(*you)
			}
			switch {
			case n.switching:
				shimmer(say(i18n.T("正在切换并测速…", "Switching and testing…"), p.ink2), true, p)
			case n.bad:
				say(i18n.T("网页流量没有经过 Bowel", "Web traffic isn't going through Bowel"), p.ink2)
			case !n.on:
				say(i18n.T("流量不经过 Bowel · 现在也可以先选好", "Traffic doesn't go through Bowel · you can choose ahead of time"), p.ink2)
			case n.ok:
				ui.Text(n.place).Style(s.FontSize(textBody), s.TextColor(p.ink2), s.NoWrap(true), s.NoShrink(true))
				locTag(p, n.src)
				parts := []string{}
				for _, w := range []string{n.typ, n.provider} {
					if w != "" {
						parts = append(parts, w)
					}
				}
				say("· "+strings.Join(parts, " · "), p.ink2)
			case n.mode == "direct":
				direct()
			case r.Reject:
				say(fmt.Sprintf(i18n.T("命中规则的连接会被断开 · 今日 %d 次", "Connections its rules match are cut · %d today"), l.blocked), p.ink2)
			case n.direct:
				direct()
			case !n.nodes:
				say(i18n.T("添加提供商后，这里显示正在用的节点", "Once you add a provider, the node in use shows here"), p.ink2)
			case n.smartAuto:
				if n.smartActiveNode != "" {
					say(i18n.T("智能选路 · 当前活跃：", "Smart · live: ")+display(n.smartActiveNode), p.ink2)
				} else if n.smartBestDelay > 0 {
					say(fmt.Sprintf(i18n.T("智能选路 · 最快 %s · %d ms", "Smart · best %s · %d ms"), display(n.smartBestNode), n.smartBestDelay), p.ink2)
				} else {
					say(i18n.T("智能选路 · 按流量动态选节点", "Smart · picking nodes per connection"), p.ink2)
				}
			case n.locked:
				say(i18n.T("没有可用节点，连接已断开，不改为直接连接", "No usable node: connections are cut, not sent direct"), p.signal)
			default:
				say(fmt.Sprintf(i18n.T("「%s」范围内的节点都不可用", "None of the nodes %s may use work"), n.name), p.signal)
			}
		})
	})
}

// flowButtons are the headline's: the node, the strategy, or what there is
// to do when there is neither.
func (u *UI) flowButtons(p *pal, l flowHeadLook) {
	switch {
	case l.mode == "direct":
		pill(p, i18n.T("切换到规则模式", "Switch to rule mode"), false).OnClick(func() { u.setMode("rule") })
	case !l.nodes:
		pill(p, i18n.T("添加提供商", "Add provider"), true).OnClick(func() { u.page.Set("providers") })
	case l.mode == "rule" && !l.picks:
		pill(p, i18n.T("查看规则", "View rules"), false).OnClick(func() {
			u.openRoutes(l.rid, "")
			u.cellTab().Set("rules")
		})
	default:
		if !u.home.layout().wide { // its nodes are in sight
			pill(p, i18n.T("换节点", "Change node"), true).Key("change").OnClick(func() { u.openDrawer(l.rid) })
		}
		if l.imported {
			return
		}
		b := ui.ButtonBase().Key("policy").Label(i18n.T("节点策略", "Node strategy") + " " + l.label).Tooltip(i18n.T("换策略", "Change the strategy")).OnClick(func() { u.openDrawer(l.rid) })
		col := ctlFrame(b, p, ctlPlain, ctlM)
		b.Children(func() {
			ctlWord(p, i18n.T("策略", "Strategy"), p.mute, 500)
			ctlWord(p, l.label, col, 600)
			chevron(p.ink2, false)
		})
	}
}

// setMode asks the app for mode m, unless it is the one in use.
func (u *UI) setMode(m string) {
	if u.snap.Peek().Mode != m && u.app != nil {
		u.do(func() error { return u.app.setMode(m) })
	}
}

// exitCompact is 当前出口 squeezed.
func (u *UI) exitCompact(p *pal, v string) {
	now := u.heroNowOf(p, false)
	sub := func() string {
		var parts []string
		if n := now.Get(); n.ok && n.on && !n.hijacked && n.tested && !n.timedOut && n.delay > 0 {
			parts = append(parts, fmt.Sprintf("%d ms", n.delay))
		}
		if say := u.flowSay(); say != "" {
			parts = append(parts, say)
		}
		return strings.Join(parts, " · ")
	}
	ui.DynamicOn(u.exitLabel, func(label string) {
		u.compactWith(p, v, "exit", label, nil, func(size float32) { u.flowExitLine(p, size) }, nil, sub, nil)
	})
}

// ---- 分组出口 ----

func groupsWord() string { return i18n.T("分组出口", "Group exits") }

// groupsHead is the cell's title, and what leads on.
func (u *UI) groupsHead(p *pal, title, more string, do func()) {
	ui.Row().Key("groups-head").Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Height(28)).Children(func() {
		boardKicker(p, "groups", title, false)
		if more != "" {
			ui.Spacer()
			link(p, more, do).Style(s.NoShrink(true))
		}
	})
}

// groupsNormal is 分组出口 on the board: in the rule mode the groups that
// leave by a node of their own, each with it; in the global mode the nodes
// that answer fastest, as there is one exit to choose. A locked group keeps
// its node in every mode and stays.
func (u *UI) groupsNormal(p *pal, box ui.Rect) {
	fit := max(1, int((box.H-14-28)/routeRowH))
	pad(14).Style(s.Padding(14, paneX, 4, paneX)).Children(func() {
		type look struct {
			mode   string
			locked int
		}
		ui.DynamicOn(func() look {
			l := look{mode: u.snap.Get().Mode}
			if l.mode != "rule" {
				for _, r := range u.snap.Get().Routes {
					if r.Locked {
						l.locked++
					}
				}
			}
			return l
		}, func(l look) {
			if l.mode == "rule" {
				u.groupsHead(p, groupsWord(), "", nil)
				u.exitRows(p, box, fit, false)
				return
			}
			kept := 0 // rows for the locked groups, with a title over them
			if l.locked > 0 {
				kept = min(l.locked, 2)
				if fit-kept-1 < 1 {
					kept = 1
				}
			}
			if l.mode == "global" {
				n := fit
				if kept > 0 {
					n = max(1, fit-kept-1)
				}
				u.fastRows(p, n)
			} else {
				u.groupsHead(p, groupsWord(), "", nil)
				ui.Text(i18n.T("规则暂停，切换到规则模式后生效", "Rules are paused; the groups take effect again in rule mode")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Margin(4, 0, 0, 0), s.MaxLines(2))
			}
			if kept == 0 {
				return
			}
			ui.Spacer()
			say := i18n.T("已锁定出口 · 不受全局模式影响", "Exit locked · not affected by global mode")
			if l.mode == "direct" {
				say = i18n.T("已锁定出口 · 不受直连模式影响", "Exit locked · not affected by direct mode")
				kept = min(l.locked, fit-1)
			}
			ui.Text(say).Style(s.FontSize(textLabel), s.TextColor(p.mute), s.SingleLine(true), s.NoShrink(true), s.Margin(6, 0, 2, 0))
			u.exitRows(p, box, max(1, kept), true)
		})
	})
}

// exitItems are the groups whose node can be chosen, n rows at most, locked:
// the locked ones alone. 其他流量 is the hero's. What has no room is one row
// more that says how many; those that don't work are never among them while
// others are.
func (u *UI) exitItems(p *pal, w float32, n int, locked bool) []routeRowItem {
	all := slices.DeleteFunc(u.routeRows(p, w, 0, true, false), func(it routeRowItem) bool {
		return it.rid == routes.Default && !locked || !it.opens || locked && !it.locked
	})
	if len(all) <= n {
		return all
	}
	down := func(it routeRowItem) bool {
		_, say := lockNow(u.route(it.rid))
		return say != "" || it.hasNode && it.node.Tested && it.node.Delay <= 0 || !it.hasNode && !u.route(it.rid).Direct
	}
	keep := max(1, n-1)
	if n == 1 { // the row of how many more is all there is room for
		keep = 0
	}
	in := map[string]bool{}
	for _, bad := range []bool{true, false} {
		for _, it := range all {
			if len(in) < keep && down(it) == bad {
				in[it.rid] = true
			}
		}
	}
	more := routeRowItem{kind: "more", rid: "more"}
	out := slices.DeleteFunc(slices.Clone(all), func(it routeRowItem) bool {
		if in[it.rid] {
			return false
		}
		more.hidden = append(more.hidden, it.rid)
		if down(it) {
			more.down++
		}
		return true
	})
	return append(out, more)
}

// exitRows are exitItems' rows.
func (u *UI) exitRows(p *pal, box ui.Rect, n int, locked bool) {
	items := func() []routeRowItem { return u.exitItems(p, box.W-2*paneX, n, locked) }
	ui.Column().Key("exit-rows").Style(s.NoShrink(true), s.Margin(0, -rowReach(p))).Children(func() {
		ui.Show(func() bool { return len(items()) == 0 }, func() {
			ui.Text(i18n.T("没有可以选择节点的分组", "No group chooses a node")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Padding(8, paneX))
		})
		ui.ForStore(items, func(r routeRowItem) string { return r.kind + ":" + r.rid }, func(rs *ui.Store[routeRowItem]) {
			if rs.Peek().kind == "more" {
				u.groupsMore(p, rs)
				return
			}
			u.exitRow(p, rs)
		})
	})
}

// exitRow is a group and the node it leaves by; a press opens the drawer,
// where the node and the strategy are chosen.
// rowReach is how far a board's rows go past its text: to the cell's
// edge, or short of it where the skin draws the cell as a plate of its own,
// smaller than the cell.
func rowReach(p *pal) float32 {
	if p.draws("cell") {
		return paneX - 5
	}
	return paneX
}

func (u *UI) exitRow(p *pal, rs *ui.Store[routeRowItem]) {
	rid := rs.Peek().rid
	b := ui.ButtonBase().Key(rid).Group().Style(s.Direction(s.Horizontal), s.Gap(10), s.Height(routeRowH), s.NoShrink(true), s.Align(s.Center), s.Padding(0, rowReach(p)), s.Hover(s.Background(p.hover))).
		Label(func() string { r := rs.Get(); return strings.TrimRight(r.name+" "+r.exit+" "+r.delay, " ") }).
		Tooltip(func() string {
			return fmt.Sprintf(i18n.T("更换「%s」的节点或策略", "Change %s's node or strategy"), rs.Get().name)
		}).
		OnClick(func() {
			if ui.Untrack(func() bool { return u.flowPicks("rule", rid) }) {
				u.openDrawer(rid)
				return
			}
			u.openRoutes(rid, "")
		})
	b.Children(func() {
		u.rowSeen(rs)
		u.shareBox("card:"+rid, rowLine(p))
		u.shareMark(rid, func() ui.Element { return swatch(p.routeColor(rid), 8).Style(s.NoShrink(true)) })
		ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true), s.Width(func() float32 { return rs.Get().nameRoom() })).Children(func() { u.rowName(p, rs) })
		ui.Row().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)).Children(func() { u.rowExit(p, rs, func() bool { return false }) })
		ui.Row().Style(s.MinWidth(48), s.NoShrink(true), s.Justify(s.End)).Children(func() { u.rowDelay(p, rs, false) })
	})
}

// nameRoom is how wide the names' column is, with the locks' beside it.
func (r routeRowItem) nameRoom() float32 {
	if r.anyLocked {
		return r.nameW + 16
	}
	return r.nameW
}

// groupsMore is the row for the groups there is no room for; it opens the
// cell, which has them all.
func (u *UI) groupsMore(p *pal, rs *ui.Store[routeRowItem]) {
	ui.ButtonBase().Key("groups-more").Group().Style(s.Direction(s.Horizontal), s.Gap(8), s.Height(routeRowH), s.NoShrink(true), s.Align(s.Center), s.Padding(0, paneX), s.Hover(s.Background(p.hover))).
		OnClick(func() { u.home.open("groups", "") }).Children(func() {
		ui.Dynamic(func() {
			r := rs.Get()
			ui.Row().Style(s.Gap(3), s.NoShrink(true)).Children(func() {
				for _, rid := range r.hidden[:min(len(r.hidden), 6)] {
					swatch(p.routeColor(rid), 7)
				}
			})
			ui.Textf(i18n.T("还有 %d 个分组", "%d more groups"), len(r.hidden)).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink2), s.NoWrap(true))
			if r.down > 0 {
				ui.Textf(i18n.T("· %d 个不可用", "· %d down"), r.down).Style(s.FontSize(textMeta), s.TextColor(p.signal), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			}
		})
		ui.Spacer()
		ui.Text(i18n.T("展开 →", "Open →")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.NoWrap(true), s.GroupHover(s.TextColor(p.ink)))
	})
}

// fastRows are, in the global mode, the n nodes that answer fastest: a
// press sends everything by one.
func (u *UI) fastRows(p *pal, n int) {
	type head struct{ nodes int }
	ui.DynamicOn(func() head { return head{len(u.snap.Get().Nodes)} }, func(h head) {
		if h.nodes == 0 {
			u.groupsHead(p, i18n.T("延迟最低的节点", "Fastest nodes"), "", nil)
			return
		}
		u.groupsHead(p, i18n.T("延迟最低的节点", "Fastest nodes"), fmt.Sprintf(i18n.T("全部 %d 个 →", "All %d →"), h.nodes), func() { u.openDrawer(routes.Default) })
	})
	fast := func() []NodeView {
		var out []NodeView
		for _, nd := range u.snap.Get().Nodes {
			if nd = nd.On(routes.Default); nd.Tested && nd.Delay > 0 {
				nd.History = nil
				out = append(out, nd)
			}
		}
		slices.SortStableFunc(out, func(a, b NodeView) int { return cmp.Compare(a.Delay, b.Delay) })
		return out[:min(len(out), n)]
	}
	ui.Column().Key("fast").Style(s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return len(fast()) == 0 }, func() {
			ui.Text(func() string {
				if len(u.snap.Get().Nodes) == 0 {
					return i18n.T("还没有节点", "No nodes yet")
				}
				return i18n.T("还没有测速结果", "No test results yet")
			}).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Padding(8, 0))
		})
		ui.ForStore(fast, func(nd NodeView) string { return nd.Name }, func(st *ui.Store[NodeView]) {
			name := st.Peek().Name
			on := func() bool { return u.route(routes.Default).Node == name }
			ui.ButtonBase().Key(name).Style(s.Direction(s.Horizontal), s.Gap(9), s.Height(routeRowH), s.NoShrink(true), s.Align(s.Center), s.Margin(0, -paneX), s.Padding(0, paneX),
				s.Hover(s.Background(p.hover)), ruleB(p), s.BorderColor(p.hair2)).
				Label(st.Peek().Display).OnClick(func() { u.do(func() error { return u.app.selectNode(routes.Default, name) }) }).Children(func() {
				ui.DynamicOn(func() string { return nodeFlag(st.Get()) }, func(f string) { flagBadge(p, f, 14) })
				ui.Text(func() string { return st.Get().Display }).Style(s.FontSize(textRow), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				ui.Text(func() string {
					return protoShort(st.Get().Type) + " · " + u.providerName(st.Get().Provider)
				}).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0))
				ui.Box().Style(s.Width(12), s.NoShrink(true)).Children(func() {
					ui.Show(on, func() { ui.Text("✓").Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(p.ink)) })
				})
				ui.Text(func() string { return fmtDelay(st.Get()) }).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.FontWeight(600), s.NoWrap(true), s.NoShrink(true),
					s.TextColor(func() s.Color { n := st.Get(); return delayColor(p, n.Delay, n.Tested) }))
			})
		})
	})
}

// The table's columns, after the group and the node.
const (
	flowPolicyW = 92
	flowDelayW  = 70
	flowConnsW  = 52
	flowRateW   = 84
	flowTodayW  = 96
)

// flowToday is flowTodayW, or with large text what its words take.
func flowToday(p *pal) float32 {
	if p.largeText {
		return flowTodayW + 22
	}
	return flowTodayW
}

// flowCols are which of the table's columns there is room for.
type flowCols struct{ policy, conns bool }

// flowColsFor are the table's columns in a cell w wide. The node's name
// keeps flowNodeMin: short of that the strategy goes first, which the
// drawer has too, then the connections.
func flowColsFor(w float32) flowCols {
	const flowNodeMin, gap = 130, 10
	c := flowCols{true, true}
	left := w - 2*paneX - 8 - 70 - flowPolicyW - flowDelayW - flowConnsW - flowRateW - flowTodayW - 7*gap
	if left < flowNodeMin {
		c.policy = false
		left += flowPolicyW + gap
	}
	if left < flowNodeMin {
		c.conns = false
	}
	return c
}

// rowSeen has a row's node tested while the row shows.
func (u *UI) rowSeen(rs *ui.Store[routeRowItem]) {
	type seen struct{ name, url string }
	ui.DynamicOn(func() seen {
		if r := rs.Get(); r.hasNode {
			return seen{r.node.Name, r.url}
		}
		return seen{}
	}, func(t seen) {
		if t.name != "" {
			u.see(t.name, t.url)
		}
	})
}

// rowName is a row's group: its name, and its lock.
func (u *UI) rowName(p *pal, rs *ui.Store[routeRowItem]) {
	rid := rs.Peek().rid
	u.share(routeNameMatch{rid}, "route:"+rid, func() ui.Element {
		return ui.Text(func() string { return rs.Get().name }).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.MaxWidth(func() float32 { return rs.Get().nameW }), s.SingleLine(true)).
			Tooltip(func() string {
				if r := rs.Get(); r.cut {
					return r.name
				}
				return ""
			})
	})
	ui.Show(func() bool { return rs.Get().locked }, func() {
		lockMark(p, func() RouteView { return u.route(rid) }, 11)
	})
}

// rowExit is where a row's group leaves: its node, or what it does
// instead; under lit, underlined with the pointer on it.
func (u *UI) rowExit(p *pal, rs *ui.Store[routeRowItem], lit func() bool) {
	rid := rs.Peek().rid
	type exitKey struct {
		hasNode, busy bool
		flag          string
	}
	u.share(routeExitMatch(rid), "exit:"+rid, func() ui.Element {
		return ui.Row().Style(s.Shrink(1), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(func() exitKey {
				r := rs.Get()
				return exitKey{r.hasNode, r.busy, nodeFlag(r.node)}
			}, func(k exitKey) {
				text := func() ui.Element {
					return shimmer(ui.Text(func() string { return rs.Get().exit }).Style(s.FontSize(textRow), s.FontWeight(600), s.TextColor(p.ink), s.Shrink(1), s.MinWidth(0), s.SingleLine(true),
						s.When(lit, s.GroupHover(s.Underline(true)))).ContentTransition(morphText), k.busy, p)
				}
				if k.hasNode {
					flagged(p, rs.Peek().node, 13.5, func() { text() }).Style(s.Shrink(1), s.MinWidth(0))
					return
				}
				text()
			})
		})
	})
}

// rowDelay is how fast a row's node answers; dash: "—" with no node.
func (u *UI) rowDelay(p *pal, rs *ui.Store[routeRowItem], dash bool) {
	rid := rs.Peek().rid
	type delay struct {
		ok, bad bool
		text    string
	}
	ui.DynamicOn(func() delay {
		r := rs.Get()
		return delay{r.hasNode, r.hasNode && r.node.Tested && r.node.Delay <= 0, r.delay}
	}, func(d delay) {
		switch {
		case d.bad:
			failedDelay(p, rs.Peek().node, 11)
		case d.ok:
			t := ui.Text(func() string { return rs.Get().delay }).Style(s.FontSize(textMeta), s.FontWeight(600), s.FontFeatures("tnum"), s.NoWrap(true),
				s.TextColor(func() s.Color { n := rs.Get().node; return delayColor(p, n.Delay, n.Tested) }))
			if rs.Peek().delayShared {
				t.Style(fly(delayMatch{rid}))
			}
		case dash:
			ui.Text("—").Style(s.FontSize(textMeta), s.TextColor(p.mute))
		}
	})
}

// groupsRow is a group's row in the table: its color and name, the node it
// leaves by, how it chooses, the delay, and what goes through it. A press
// shows the group alone; on the node or the strategy, it opens the drawer.
func (u *UI) groupsRow(p *pal, rs *ui.Store[routeRowItem], cols flowCols) {
	rid := rs.Peek().rid
	on := func() bool { return u.focused() == rid }
	dim := func() float32 {
		if rs.Get().dim {
			return .4
		}
		return 1
	}
	pick := func() bool { return u.picks(u.route(rid)) && len(u.snap.Get().Nodes) > 0 }
	openDrawer := func() {
		if ui.Untrack(pick) && !u.home.layout().wide { // there its nodes show beside the table
			u.openDrawer(rid)
			return
		}
		u.focusOn(rid)
	}
	row := ui.Row().Key(rid).Style(s.Gap(10), s.Height(40), s.NoShrink(true), s.Align(s.Center), s.Padding(0, paneX), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(p.hover)), s.When(on, s.Background(p.card), s.Hover(s.Background(p.card))), ui.LiveOpacity(dim)).
		OnClick(func() { u.focusOn(rid) })
	row.Children(func() {
		ui.Show(on, func() {
			ui.Box().Key("on").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(3), s.Background(p.routeColor(rid))).IgnoreInput(true)
		})
		u.rowSeen(rs)
		u.shareBox("card:"+rid, rowLine(p))
		u.shareMark(rid, func() ui.Element { return swatch(p.routeColor(rid), 8).Style(s.NoShrink(true)) })
		// The name is the button of the row, for the keyboard and for a
		// screen reader.
		ui.ButtonBase().Key("name").Style(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer), s.NoShrink(true),
			s.Width(func() float32 { return rs.Get().nameRoom() })).
			Role(ui.RoleToggleButton).Checked(on).OnClick(func() { u.focusOn(rid) }).Children(func() { u.rowName(p, rs) })
		if cols.policy {
			word := func() string { return u.policyLong(u.route(rid)) }
			ui.ButtonBase().Key("policy").Group().Style(s.Width(flowPolicyW), s.NoShrink(true), s.Align(s.Start), s.Justify(s.Start)).Label(func() string { return i18n.T("节点策略", "Node strategy") + " " + word() }).OnClick(openDrawer).Children(func() {
				ui.Text(word).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.When(pick, s.GroupHover(s.TextColor(p.ink), s.Underline(true))))
			})
		}
		ui.ButtonBase().Key("node").Group().Style(s.Direction(s.Horizontal), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Start), s.Height(s.Fill)).
			OnClick(openDrawer).Children(func() { u.rowExit(p, rs, pick) })
		ui.Row().Style(s.Width(flowDelayW), s.NoShrink(true), s.Justify(s.End)).Children(func() { u.rowDelay(p, rs, true) })
		reject := func() bool { return u.route(rid).Reject }
		num := func(w float32, f func() string) {
			ui.Text(f).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.ink2), s.Width(w), s.NoShrink(true), s.NoWrap(true), s.TextAlign(s.End))
		}
		if cols.conns {
			num(flowConnsW, func() string {
				if n := u.flowOf(u.tick.Get(), rid).conns; n > 0 {
					return fmt.Sprint(n)
				}
				return "—"
			})
		}
		num(flowRateW, func() string {
			if d := u.flowOf(u.tick.Get(), rid).down; d > 0 {
				return fmtRate(d)
			}
			return "—"
		})
		ui.Column().Style(s.Width(flowToday(p)), s.NoShrink(true), s.Gap(4), s.Align(s.End)).Children(func() {
			ui.Text(func() string {
				if reject() {
					return fmt.Sprintf(i18n.T("拦截 %d 次", "Blocked %d×"), u.tick.Get().Blocked)
				}
				return fmt.Sprintf("%s · %d%%", fmtBytes(int64(float64(u.tick.Get().TodayDown)*u.route(rid).Share)), sharePct(u.route(rid).Share))
			}).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.ink2), s.NoWrap(true))
			ui.Box().Style(s.Width(s.Fill), s.Height(3), s.Radius(p.r(radiusMark)), s.Background(p.hair2)).Children(func() {
				ui.Box().Style(s.Height(s.Fill), s.Radius(p.r(radiusMark)), s.Background(p.routeColor(rid)), s.Width(func() s.Length {
					var most float64
					for _, r := range u.snap.Get().Routes {
						most = max(most, r.Share)
					}
					if most <= 0 {
						return s.Percent(0)
					}
					return s.Percent(float32(u.route(rid).Share / most * 100))
				}))
			})
		})
	})
}

// groupsExpanded is 分组出口 open: every group in a table, with what goes
// through each.
func (u *UI) groupsExpanded(p *pal, box ui.Rect) { u.groupsTable(p, box, false) }

// groupsTable is the table, as the open cell has it or, wide, as a large
// window's board does, which has no way back to show.
func (u *UI) groupsTable(p *pal, box ui.Rect, wide bool) {
	cols := flowColsFor(box.W)
	head := func(title func()) { u.detailHead(p, "groups", groupsWord(), title, nil) }
	if wide {
		head = func(func()) { u.groupsWideHead(p) }
	}
	head(func() {
		ui.DynamicOn(func() string { return u.snap.Get().Mode }, func(m string) {
			t := fmt.Sprintf(i18n.T("%d 个分组", "%d groups"), len(u.snap.Peek().Routes))
			switch m {
			case "global":
				t = i18n.T("全局模式 · 规则暂停", "Global mode · rules paused")
			case "direct":
				t = i18n.T("直连模式 · 规则暂停", "Direct mode · rules paused")
			}
			detailTitle(p, t)
		})
	})
	ui.Row().Key("flow-cols").Style(s.Gap(10), s.Padding(8, paneX, 6, paneX), s.Align(s.Center), ruleB(p), s.BorderColor(p.hair)).Children(func() {
		col := func(w float32, name string, end bool) {
			t := tableHeadText(p, name, p.mute)
			if w > 0 {
				t.Style(s.Width(w), s.NoShrink(true))
			} else {
				t.Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			}
			if end {
				t.Style(s.TextAlign(s.End))
			}
		}
		ui.Box().Style(s.Width(8), s.NoShrink(true))
		tableHeadText(p, i18n.T("分组", "Group"), p.mute).Style(s.NoShrink(true), s.Width(func() float32 {
			rows := u.routeRows(p, box.W-2*paneX, 0, true, false)
			if len(rows) == 0 {
				return routeNameMin
			}
			return rows[0].nameRoom()
		}))
		if cols.policy {
			col(flowPolicyW, i18n.T("策略", "Strategy"), false)
		}
		col(0, i18n.T("节点", "Node"), false)
		col(flowDelayW, i18n.T("延迟", "Delay"), true)
		if cols.conns {
			col(flowConnsW, i18n.T("连接", "Conns"), true)
		}
		col(flowRateW, i18n.T("速度", "Speed"), true)
		col(flowToday(p), i18n.T("今日", "Today"), true)
	})
	ui.ScrollView().Key("flow-table").Style(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.ForStore(func() []routeRowItem { return u.routeRows(p, box.W-2*paneX, 0, true, false) }, func(r routeRowItem) string { return r.rid }, func(rs *ui.Store[routeRowItem]) {
			u.groupsRow(p, rs, cols)
		})
	})
	ui.Row().Style(s.Gap(12), s.Padding(10, paneX, 14, paneX), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(i18n.T("点击分组，线路、流量和应用只显示它的数据", "Press a group to show it alone on the map, in traffic and in apps")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
		ui.DynamicOn(func() bool { return u.snap.Get().Imported != nil }, func(imported bool) {
			word := i18n.T("在「路由组」中修改规则和范围 →", "Change rules and ranges in Routes →")
			if imported { // nothing there is changed by hand
				word = i18n.T("在「路由组」中查看规则 →", "View the rules in Routes →")
			}
			link(p, word, func() { u.openRoutes(ui.Untrack(u.heroRoute), "") })
		})
	})
}

// groupsCompact is 分组出口 squeezed.
func (u *UI) groupsCompact(p *pal, v string, h float32) {
	paused := func() bool { return u.snap.Get().Mode != "rule" }
	// With a narrow column there is room for the groups themselves.
	if v == "column" && h >= 150 {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(space3, space4), s.Gap(space1), s.Overflow(s.Clip), s.ClipInset(s.Inset{Bottom: 12})).Children(func() {
			cellKicker(p, "groups", groupsWord())
			ui.Show(paused, func() {
				ui.Text(i18n.T("规则暂停", "Rules paused")).Style(s.FontSize(textMeta), s.TextColor(p.mute))
			}, func() {
				ui.Column().Key("rows").Style(s.Margin(4, 0, 0, 0), s.MinWidth(0)).Children(func() { u.compactRouteRows(p) })
			})
		})
		return
	}
	own := func() []RouteView {
		return slices.DeleteFunc(slices.Clone(u.heroChoices()), func(r RouteView) bool { return r.ID == routes.Default })
	}
	u.compactWith(p, v, "groups", groupsWord(), nil, func(size float32) {
		ui.Text(func() string {
			if paused() {
				return i18n.T("规则暂停", "Rules paused")
			}
			return fmt.Sprintf(i18n.T("%d 个分组", "%d groups"), len(own()))
		}).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(p.ink), s.NoWrap(true), s.NoShrink(true))
	}, nil, func() string {
		if paused() {
			return ""
		}
		var parts []string
		for _, r := range own() {
			word := u.exitWord(r)
			if n, ok := u.node(r.Node); ok && !r.Direct {
				word = n.Display // without its flag
			}
			parts = append(parts, r.Name+" "+word)
		}
		return strings.Join(parts, " · ")
	}, nil)
}

// flowExitLine is the headline in a squeezed cell.
func (u *UI) flowExitLine(p *pal, size float32) {
	now := u.heroNowOf(p, false)
	u.share(exitMatch{"default"}, "exit", func() ui.Element {
		return ui.Row().Style(s.Shrink(1), s.MinWidth(0), s.MaxWidth(s.Fill), s.Overflow(s.Clip)).Children(func() {
			ui.DynamicOn(func() heroExitLook {
				n := now.Get()
				return heroExitLook{n.ok && !n.hijacked, n.flag, size, n.switching}
			}, func(l heroExitLook) {
				text := func() { heroExitText(p, now, size, l.switching, false).Style(s.Shrink(1), s.MinWidth(0)) }
				if l.ok {
					flagged(p, u.heroEx(ui.Untrack(now.Get)), size, text).Style(s.Shrink(1), s.MinWidth(0))
					return
				}
				text()
			})
		})
	})
}

// ---- 接管 ----

// takeHeadWord is 接管's state, in a word.
func (u *UI) takeHeadWord() (string, bool) {
	t := u.snap.Get().Takeover
	switch {
	case u.pending("takeover") && !t.On:
		return i18n.T("正在关闭…", "Turning off…"), false
	case u.pending("takeover"):
		return i18n.T("正在接管…", "Taking over…"), false
	case t.On && t.System.Wanted && t.System.Status == "hijacked":
		return i18n.T("接管失效", "Takeover lost"), true
	case t.On:
		return i18n.T("正在接管", "Taking over"), false
	}
	return i18n.T("未接管", "Not taken over"), false
}

// takeState is the dot and the word of 接管's state.
func (u *UI) takeState(p *pal) ui.Element {
	return u.share(heroStateMatch{}, "state", func() ui.Element {
		return ui.Row().Key("take-state").Style(s.Gap(6), s.Align(s.Center), s.Shrink(1), s.MinWidth(0)).Children(func() {
			col := func() s.Color {
				_, bad := u.takeHeadWord()
				switch {
				case bad:
					return p.signal
				case u.snap.Get().Takeover.On:
					return p.good
				}
				return p.faint
			}
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(p.r(radiusTag)), s.NoShrink(true), s.Background(col))
			ui.DynamicOn(func() bool { return u.pending("takeover") }, func(busy bool) {
				shimmer(ui.Text(func() string { w, _ := u.takeHeadWord(); return w }).Style(s.FontSize(textMeta), s.FontWeight(600), s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
					s.TextColor(func() s.Color {
						if _, bad := u.takeHeadWord(); bad {
							return p.signal
						}
						return p.ink
					})), busy, p)
			})
		})
	})
}

// choiceWord is a word that is a choice: in ink and underlined while it is
// on, gray while not. one: it is one
// of a set, rather than a switch.
func (u *UI) choiceWord(p *pal, key, word, tip string, one bool, size float32, on, busy func() bool, m any, click func()) ui.Element {
	role := ui.RoleSwitch
	if one {
		role = ui.RoleRadio
	}
	b := ui.ButtonBase().Key(key).Group().Style(s.Direction(s.Vertical), s.Align(s.Start), s.NoShrink(true), s.Cursor(s.CursorPointer)).
		Label(word).Tooltip(tip).Role(role).Checked(on).OnClick(click)
	if p.brackets() {
		picked(b.Style(s.Padding(3, 8), s.Margin(-3, -8)), p, on)
	}
	type look struct{ on, busy bool }
	return b.Children(func() {
		ui.DynamicOn(func() look { return look{on(), busy()} }, func(l look) {
			col := offWord(p)
			if l.on {
				col = p.ink
			}
			u.share(m, key, func() ui.Element {
				t := dispIn(ui.Text(word), p, col).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(col), s.NoWrap(true))
				if !l.on {
					t.Style(s.GroupHover(s.TextColor(p.ink2)))
				}
				return shimmer(t, l.busy, p)
			})
			line := ui.Box().Style(s.Height(2), s.Margin(2, 0, 0, 0), s.AlignSelf(s.Stretch))
			if l.on && !p.brackets() {
				line.Style(s.Background(p.ink))
			}
		})
	})
}

func wayTip(id string) string {
	if id == "tun" {
		return i18n.T("接管所有应用，包括命令行、Docker 和游戏", "Takes over every app, command lines, Docker and games among them")
	}
	return i18n.T("接管使用系统代理设置的应用，例如浏览器", "Takes over apps that use the system proxy setting, such as browsers")
}

// wayOn says whether way id takes over now: each is turned by itself, and
// both may be.
func (u *UI) wayOn(id string) bool { return u.snap.Get().Takeover.On && u.wayPicked(id) }

// turnWay turns way id on or off.
func (u *UI) turnWay(id string) {
	if u.app == nil || u.pending("entry:sys") || u.pending("entry:tun") || u.pending("takeover") {
		return
	}
	on := !ui.Untrack(func() bool { return u.wayOn(id) })
	u.do(func() error {
		if id == "tun" {
			return u.app.setTun(on)
		}
		return u.app.setSystemProxy(on)
	})
}

// takeWays are the ways of taking over, as words.
func (u *UI) takeWays(p *pal, size float32) {
	ui.Row().Key("ways").Style(s.Gap(choiceGap), s.Align(s.Start)).Children(func() {
		for _, id := range []string{"sys", "tun"} {
			u.choiceWord(p, id, wayWord(id), wayTip(id), false, size, func() bool { return u.wayOn(id) }, func() bool { return u.pending("entry:" + id) }, entryMatch{id}, func() { u.turnWay(id) })
		}
	})
}

// takeVPN is the one way a tablet's system has, its VPN, in place of the
// ways: there is nothing to choose, and the cell's switch turns it.
func (u *UI) takeVPN(p *pal) {
	on := func() bool { return u.snap.Get().Takeover.On }
	ui.DynamicOn(on, func(on bool) {
		col := offWord(p)
		if on {
			col = p.ink
		}
		dispIn(ui.Text("VPN"), p, col).Key("vpn").Style(s.FontSize(textPage), s.FontWeight(600), s.TextColor(col), s.NoWrap(true))
	})
}

// takeSay is what the ways chosen take over.
func (u *UI) takeSay() (string, bool) {
	t := u.snap.Get().Takeover
	switch {
	case t.Tun.Asking:
		return tunAskWait(), false
	case u.pending("entry:tun") && t.Tun.Status == "install":
		return i18n.T("正在安装，请在系统弹窗中确认…", "Installing; confirm in the system dialog…"), false
	case u.pending("entry:sys"), u.pending("entry:tun"), u.pending("takeover"):
		return i18n.T("正在切换…", "Switching…"), false
	case t.On && t.Tun.Wanted && t.Tun.Status == "error":
		return t.Tun.Detail, true
	case t.On && t.System.Wanted && t.System.Status == "hijacked":
		return i18n.T("系统代理已被其他程序修改", "Another app changed the system proxy"), true
	case t.On && t.System.Wanted && t.System.Status == "error":
		return i18n.T("接管失败 · ", "Takeover failed · ") + t.System.Detail, true
	case !t.Tun.Wanted && t.Tun.Status == "install" && t.Tun.Detail != "": // the last try stopped half way
		return t.Tun.Detail, true
	case !t.On:
		return i18n.T("未接管，所有应用直接连接", "Not taken over: every app connects directly"), false
	case t.Tun.Wanted, onMobile, tabletTest:
		return i18n.T("接管所有应用", "Taking over every app"), false
	}
	return i18n.T("接管使用系统代理的应用，例如浏览器", "Taking over apps that use the system proxy, such as browsers"), false
}

func modeTip(m string) string {
	switch m {
	case "global":
		return i18n.T("所有流量使用「其他流量」的节点，规则暂停", "All traffic uses Other's node; rules are paused")
	case "direct":
		return i18n.T("所有流量直接连接，不经过节点，用于排查网络问题", "All traffic connects directly, through no node. For troubleshooting the network")
	}
	return i18n.T("按规则把流量分到各个分组，适合日常使用", "Sends traffic to the groups by rule. For day to day use")
}

// modeSay is what the mode in use does.
func (u *UI) modeSay() string {
	sn := u.snap.Get()
	kept := u.anyLocked() // locked groups keep their nodes in every mode
	switch sn.Mode {
	case "global":
		ex, _, ok := u.heroExitNode(routes.Default)
		if !ok {
			ex, ok = u.node(u.route(routes.Default).Node)
			ok = ok && !u.route(routes.Default).Direct
		}
		switch {
		case ok && kept:
			return fmt.Sprintf(i18n.T("除已锁定的分组外，流量都使用 %s，规则暂停", "All but the locked groups use %s; rules are paused"), ex.Display)
		case ok:
			return fmt.Sprintf(i18n.T("所有流量使用 %s，规则暂停", "All traffic uses %s; rules are paused"), ex.Display)
		}
		return i18n.T("所有流量使用同一个节点，规则暂停", "All traffic uses one node; rules are paused")
	case "direct":
		if kept {
			return i18n.T("除已锁定的分组外，流量都直接连接，规则暂停", "All but the locked groups connect directly; rules are paused")
		}
		return i18n.T("所有流量直接连接，规则暂停", "All traffic connects directly; rules are paused")
	}
	if sn.Imported != nil {
		return fmt.Sprintf(i18n.T("按导入配置「%s」的规则分流", "By the rules of the imported config %s"), sn.Imported.Name)
	}
	if sn.Below != nil {
		return fmt.Sprintf(i18n.T("先按你的规则分流，其余按「%s」的规则", "Your rules first, then those of %s"), sn.Below.Name)
	}
	return fmt.Sprintf(i18n.T("按 %d 条规则分到各组，其余使用「其他流量」", "%d rules send traffic to the groups, the rest is Other's"), sn.RuleCount)
}

// takeModes are the three modes, as words.
func (u *UI) takeModes(p *pal, size float32) {
	ui.Row().Key("modes").Role(ui.RoleRadioGroup).Label(i18n.T("模式", "Mode")).Style(s.Gap(choiceGap), s.Align(s.Start)).Children(func() {
		for _, m := range []string{"rule", "global", "direct"} {
			on := func() bool { return u.snap.Get().Mode == m }
			u.choiceWord(p, m, modeWord(m), modeTip(m), true, size, on, func() bool { return on() && u.pending("mode") }, modeWordMatch{m}, func() { u.setMode(m) })
		}
	})
}

// dispWidth is how wide word is as disp draws it, in p's display face.
func (p *pal) dispWidth(word string, size float32, weight int) float32 {
	face := p.face(s.Of(s.FontSize(p.measureSize(size)), s.FontWeight(weight)))
	if p.display != "" {
		face = s.Of(face, s.Font(p.display))
	}
	return ui.ShapeText(word, face, 0).Width
}

// choiceGap is what is between the words of a choiceCell.
const choiceGap = 20

// choiceSize is how large words are in a cell w wide: as large as 25, and
// all on one line.
func choiceSize(p *pal, w float32, words ...string) float32 {
	room := w - 2*paneX - choiceGap*float32(len(words)-1)
	size := float32(25)
	for ; size > 14; size-- {
		var sum float32
		for _, word := range words {
			sum += p.dispWidth(word, size, 600)
		}
		if sum <= room {
			break
		}
	}
	return size
}

// choiceCell is a cell of words to choose from: its title, with what
// stands beside it, the words, a sentence on what is chosen, and a foot.
// 模式 and 接管 are both one, so that their words are in line.
func (u *UI) choiceCell(p *pal, title, words func(), say func() (string, bool), foot func()) {
	pad(14).Style(s.Padding(14, paneX, 14, paneX)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Height(28)).Children(title)
		ui.Column().Style(s.Margin(8, 0, 0, 0), s.NoShrink(true)).Children(words)
		get := func() string { t, _ := say(); return t }
		ui.Text(get).Style(s.FontSize(textMeta), s.MaxLines(2), s.Ellipsis("…"), s.Margin(9, 0, 0, 0), s.TextColor(func() s.Color {
			if _, bad := say(); bad {
				return p.signal
			}
			return p.mute
		})).Tooltip(get)
		ui.Spacer()
		if foot != nil {
			foot()
		}
	})
}

// ---- 模式 ----

func modesWord() string { return i18n.T("模式", "Mode") }

// modeNormal is 模式 on the board.
func (u *UI) modeNormal(p *pal, box ui.Rect) {
	u.choiceCell(p, func() { boardKicker(p, "mode", modesWord(), false) },
		func() { u.takeModes(p, choiceSize(p, box.W, modeWord("rule"), modeWord("global"), modeWord("direct"))) },
		func() (string, bool) { return u.modeSay(), false }, nil)
}

// modeCompact is 模式 squeezed.
func (u *UI) modeCompact(p *pal, v string) {
	u.compactWith(p, v, "mode", modesWord(), nil, func(size float32) {
		ui.DynamicOn(func() string { return u.snap.Get().Mode }, func(m string) {
			u.share(modeWordMatch{m}, m, func() ui.Element {
				return dispIn(ui.Text(modeWord(m)), p, p.ink).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(p.ink), s.NoWrap(true))
			})
		})
	}, nil, u.modeSay, nil)
}

// modeExpanded is 模式 open: what each mode does, the groups that keep their
// node in all of them, and what always connects directly.
func (u *UI) modeExpanded(p *pal) {
	u.detailHead(p, "mode", modesWord(), func() {
		ui.DynamicOn(func() string { return u.snap.Get().Mode }, func(m string) { detailTitle(p, fmt.Sprintf(i18n.T("%s模式", "%s mode"), modeWord(m))) })
	}, nil)
	scrollShares(ui.ScrollView().Key("mode-x").Style(s.Grow(1), s.Padding(14, paneX, 18, paneX)), func() {
		u.goSec("modes", func() {
			u.modeCards(p)
			ui.Text(u.modeSay).Style(s.FontSize(textMeta), s.Margin(8, 0, 0, 0), s.TextColor(p.mute))
			u.lockSummary(p)
		})
		u.goSec("dev", func() {
			kicker(p, i18n.T("始终直连", "Always direct")).Style(s.Margin(22, 0, 0, 0))
			ui.DynamicOn(func() any { return u.shownSettings() }, func(st any) { u.devnetSection(p, st.(settings.Settings)) })
		})
	})
}

// goSec is section id of an open cell, brought into view when the board
// asked for it (takeGo).
func (u *UI) goSec(id string, body func()) {
	h := &u.hero
	e := ui.Column().Key("sec-" + id).Children(body)
	eh := e.Size()
	ui.Watch(func() bool { return h.goSec.Get() == id && eh.Get().Height > 0 }, func(go_, _ bool) {
		if go_ {
			h.goSec.Set("")
			e.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start, Animation: &ui.Smooth})
		}
	})
}

// ---- 接管 ----

// takeNormal is 接管 on the board: the switch, the ways, and one line for
// what else there is, what needs doing first.
func (u *UI) takeNormal(p *pal, box ui.Rect) {
	u.choiceCell(p, func() {
		boardKicker(p, "takeover", i18n.T("接管", "Takeover"), false)
		u.takeState(p)
		ui.Spacer()
		u.heroSwitch(p)
	}, func() {
		if onMobile || tabletTest {
			u.takeVPN(p)
			return
		}
		u.takeWays(p, choiceSize(p, box.W, wayWord("sys"), wayWord("tun")))
	}, u.takeSay, func() { u.takeHint(p) })
}

// takeGo opens 接管 at its section sec, or 模式 at one of its.
func (u *UI) takeGo(sec string) {
	cell := "takeover"
	if sec == "modes" || sec == "dev" {
		cell = "mode"
	}
	u.home.open(cell, "")
	switch sec {
	case "tools":
		u.showTools()
	case "sources":
		u.hero.srcList.Set(true)
	}
	u.hero.goSec.Set(sec)
}

// takeHint is the line at 接管's foot: the first thing that needs doing, or
// else how it is shared.
func (u *UI) takeHint(p *pal) {
	type hint struct {
		key, text string
		col       s.Color
		busy      bool
	}
	ui.DynamicOn(func() hint {
		sn := u.snap.Get()
		t := sn.Takeover
		var locked []string
		for _, r := range sn.Routes {
			if r.Locked && (r.Refused || r.Unheld) {
				locked = append(locked, r.Name)
			}
		}
		down := sourcesDown(sn.Sources)
		switch {
		case u.pending("retake"):
			return hint{"retake", i18n.T("正在重新接管…", "Retaking…"), p.signal, true}
		case t.On && t.System.Wanted && t.System.Status == "hijacked":
			return hint{"retake", i18n.T("重新接管系统代理 ›", "Take the system proxy back ›"), p.signal, false}
		case t.Lock != nil && t.Lock.Detail != "":
			col := p.ink2
			if t.Lock.Status == "error" {
				col = p.signal
			}
			return hint{"lock", t.Lock.Detail, col, false}
		case len(sn.Nodes) == 0 && sn.Mode != "direct":
			return hint{"providers", i18n.T("添加提供商，节点会出现在分组里 ›", "Add a provider and its nodes show up in the groups ›"), p.ink, false}
		case !t.On && len(locked) > 0:
			return hint{"lock", fmt.Sprintf(i18n.T("已锁定出口的「%s」现在断开 ›", "%s: exit locked, cut off now ›"), strings.Join(locked, i18n.T("、", ", "))), p.warn, false}
		case len(toolsMissing(sn.Tools)) > 0:
			return hint{"tools", fmt.Sprintf(i18n.T("%d 个开发工具未接入流量 ›", "%d developer tools aren't on the proxy ›"), len(toolsMissing(sn.Tools))), p.warn, false}
		case len(down) > 0:
			return hint{"sources", sourcesLine(down) + " ›", p.warn, false}
		}
		if !corePorts() {
			return hint{}
		}
		if t.Lan || gatewaySupported() && u.gatewayShownOn() {
			return hint{"lan", i18n.T("局域网共享 · 已开 ›", "LAN sharing · on ›"), p.ink2, false}
		}
		return hint{"lan", i18n.T("局域网共享 · 关 ›", "LAN sharing · off ›"), p.ink2, false}
	}, func(h hint) {
		if h.key == "" {
			return
		}
		ui.ButtonBase().Key("take-hint").Style(s.AlignSelf(s.Start), s.MaxWidth(s.Fill), s.NoShrink(true)).Label(h.text).OnClick(func() {
			switch h.key {
			case "retake":
				u.issueAction("retake")
			case "providers":
				u.page.Set("providers")
			case "lock":
				u.takeGo("modes")
			default:
				u.takeGo(h.key)
			}
		}).Children(func() {
			shimmer(ui.Text(h.text).Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(h.col), s.SingleLine(true)).Tooltip(h.text), h.busy, p)
		})
	})
}

// takeCompact is 接管 squeezed: whether it takes over, and how.
func (u *UI) takeCompact(p *pal, v string) {
	sub := func() string {
		sn := u.snap.Get()
		var parts []string
		if names := u.entryNames(); (onMobile || tabletTest) && sn.Takeover.On {
			parts = append(parts, "VPN")
		} else if len(names) > 0 {
			parts = append(parts, strings.Join(names, " + "))
		}
		if sn.Takeover.Lan || gatewaySupported() && u.gatewayShownOn() {
			parts = append(parts, i18n.T("局域网共享", "LAN sharing"))
		}
		return strings.Join(parts, " · ")
	}
	var trail func()
	if v != "mini" {
		trail = func() { u.heroSwitch(p) }
	}
	u.compactWith(p, v, "takeover", i18n.T("接管", "Takeover"), nil, func(size float32) {
		if v == "mini" {
			size = 15
		}
		ui.Text(func() string { w, _ := u.takeHeadWord(); return w }).Style(s.FontSize(size), s.FontWeight(600), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.TextColor(func() s.Color {
			switch _, bad := u.takeHeadWord(); {
			case bad:
				return p.signal
			case !u.snap.Get().Takeover.On:
				return p.mute
			}
			return p.ink
		}))
	}, trail, sub, nil)
}

// takeExpanded is 接管 open, one page: the ways with their settings,
// sharing, the developer tools and where they download from.
func (u *UI) takeExpanded(p *pal) {
	u.detailHead(p, "takeover", i18n.T("接管", "Takeover"), func() {
		ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(func() { u.takeState(p) })
	}, func() { u.heroSwitch(p) })
	scrollShares(ui.ScrollView().Key("takeover-x").Style(s.Grow(1), s.Padding(14, paneX, 18, paneX)), func() {
		u.goSec("ways", func() {
			u.takeoverWays(p)
		})
		if corePorts() {
			u.goSec("lan", func() {
				kicker(p, i18n.T("局域网共享", "LAN sharing")).Style(s.Margin(22, 0, 0, 0))
				u.takeoverShare(p)
			})
		}
		u.goSec("tools", func() { u.toolsSection(p) })
		u.goSec("sources", func() { u.sourcesSection(p) })
	})
}

// lockSummary says which groups have the exit lock and what that does now.
func (u *UI) lockSummary(p *pal) {
	type look struct {
		names string
		on    bool
	}
	ui.DynamicOn(func() look {
		var names []string
		for _, r := range u.snap.Get().Routes {
			if r.Locked {
				names = append(names, r.Name)
			}
		}
		return look{strings.Join(names, i18n.T("、", ", ")), u.snap.Get().Takeover.On}
	}, func(l look) {
		if l.names == "" {
			return
		}
		say := i18n.T("在任何模式下都使用自己的节点，节点不可用时断开", "use their own nodes in every mode, cut off when none works")
		if !l.on {
			say = i18n.T("未接管，这些分组的连接已被拦截", "not taken over: these groups' connections are refused")
		}
		ui.Row().Key("lock-summary").Style(s.Gap(6), s.Margin(10, 0, 0, 0), s.Align(s.Center)).Children(func() {
			ui.Icon(lockIcon).Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(p.ink2))
			ui.RichText(func() {
				ui.Text(i18n.T("出口锁定", "Exit lock")).Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(p.ink))
				ui.Text(" · "+l.names+i18n.T("：", ": ")+say).Style(s.FontSize(textMeta), s.TextColor(p.ink2))
			}).Style(s.Shrink(1), s.MinWidth(0))
		})
	})
}

// ---- 流量 ----

// dataLeft is what the subscriptions with a quota have left in all, and
// whether one of them needs a look.
func (u *UI) dataLeft() (left int64, any, warn bool, say string) {
	var lines []string
	for _, pv := range u.snap.Get().Providers {
		us := pv.Usage
		if !pv.Enabled || us == nil || us.Total <= 0 {
			continue
		}
		l := max(0, us.Total-us.Upload-us.Download)
		left, any = left+l, true
		warn = warn || pv.Warn != ""
		line := fmt.Sprintf(i18n.T("%s 剩 %s", "%s: %s left"), pv.Name, fmtBytes(l))
		if us.Expire > 0 {
			line += i18n.T("，", ", ") + provExpiry(time.Unix(us.Expire, 0))
		}
		lines = append(lines, line)
	}
	return left, any, warn, strings.Join(lines, "\n")
}

// trafficStats are the numbers with the speed: the connections, the
// failures, today's traffic and the data left, or, with one group shown,
// its node's delay; most of them, in columns beside it, or, line, in a line
// under the bars.
func (u *UI) trafficStats(p *pal, most int, line bool) {
	stat := func(key, label string, value func() string, col func() s.Color, tip func() string) {
		var e ui.Element
		if line {
			e = ui.Row().Style(s.Gap(5), s.Align(s.Baseline))
		} else {
			e = ui.Column().Style(s.Gap(1), s.Align(s.End))
		}
		e.Key(key).Style(s.NoShrink(true)).Children(func() {
			size, weight := float32(15), 700
			if line {
				size, weight = 12.5, 650
				ui.Text(label).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.NoWrap(true))
			} else {
				ui.Text(label).Style(s.FontSize(textLabel), s.TextColor(p.mute), s.NoWrap(true))
			}
			ui.Text(value).Style(s.FontSize(size), s.FontWeight(weight), s.FontFeatures("tnum"), s.TextColor(col), s.NoWrap(true))
		})
		if tip != nil {
			e.Tooltip(tip)
		}
	}
	ink := fixedColor(p.ink)
	type look struct {
		one, left, reject bool
	}
	row := ui.Row().Key("traffic-stats").Style(s.Gap(18), s.NoShrink(true))
	if line {
		row.Style(s.Gap(8), s.Justify(s.SpaceBetween))
	}
	row.Children(func() {
		ui.DynamicOn(func() look {
			rid := u.focused()
			_, left, _, _ := u.dataLeft()
			return look{rid != "", left, rid != "" && u.route(rid).Reject}
		}, func(l look) {
			if l.reject {
				stat("blocked", i18n.T("今日拦截", "Blocked today"), func() string { return itoa(u.tick.Get().Blocked) }, ink, nil)
				return
			}
			stat("conns", i18n.T("连接", "Conns"), func() string { return itoa(u.shownFlow().conns) }, ink, nil)
			if most < 2 {
				return
			}
			stat("failed", i18n.T("失败", "Failed"), func() string { return itoa(u.shownFlow().failed) }, func() s.Color {
				if u.shownFlow().failed > 0 {
					return p.signal
				}
				return p.ink
			}, func() string {
				return i18n.T("最近 10 分钟连不上的连接", "Connections that failed in the last 10 minutes")
			})
			if most < 3 {
				return
			}
			stat("today", i18n.T("今日", "Today"), func() string { return fmtBytes(u.shownFlow().today) }, ink, func() string {
				return fmt.Sprintf(i18n.T("本月 %s", "This month %s"), fmtBytes(u.tick.Get().MonthDown))
			})
			switch {
			case most < 4:
			case l.one:
				node := func() (NodeView, bool) { n, _, ok := u.heroExitNode(u.focused()); return n, ok }
				stat("delay", i18n.T("延迟", "Delay"), func() string {
					if n, ok := node(); ok {
						return fmtDelay(n)
					}
					return "—"
				}, func() s.Color {
					if n, ok := node(); ok {
						return delayColor(p, n.Delay, n.Tested)
					}
					return p.mute
				}, nil)
			case l.left:
				stat("left", i18n.T("剩余流量", "Data left"), func() string { v, _, _, _ := u.dataLeft(); return fmtBytes(v) }, func() s.Color {
					if _, _, warn, _ := u.dataLeft(); warn {
						return p.warn
					}
					return p.ink
				}, func() string { _, _, _, say := u.dataLeft(); return say })
			}
		})
	})
}

// trafficWatch is 流量 on the board and squeezed: how fast, the last 90
// seconds, and the numbers.
func (u *UI) trafficWatch(p *pal, box ui.Rect) {
	if box.H < 120 { // a strip
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, space4), s.Gap(24), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Gap(3), s.NoShrink(true)).Children(func() {
				cellKicker(p, "traffic", trafficWord())
				u.watchSpeed(p, 20, box.W >= 500)
			})
			if box.W >= 260 {
				u.sharedBars(p, box.H-30).Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0))
			}
			if box.W >= 560 {
				u.trafficStats(p, 4, false)
			}
		})
		return
	}
	most := 4
	switch {
	case box.W < 330:
		most = 0
	case p.largeText && box.W < 440:
		most = 3
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14, paneX, 14, paneX), s.Gap(8)).Children(func() {
		ui.Column().Style(s.Gap(3), s.NoShrink(true)).Children(func() {
			boardKicker(p, "traffic", trafficWord(), false)
			u.watchSpeed(p, textPage, box.W >= 260)
		})
		u.sharedBars(p, 20).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.MaxHeight(box.W*.6)).Tooltip(i18n.T("最近 90 秒，按分组着色", "Last 90 seconds, colored by group"))
		if most > 0 {
			u.trafficStats(p, most, true)
		}
	})
}

// watchSpeed is how fast the group shown, or everything, goes.
func (u *UI) watchSpeed(p *pal, size float32, up bool) ui.Element {
	return u.share(speedMatch{}, "speed", func() ui.Element {
		return speedLine(p, func() Tick { f := u.shownFlow(); return Tick{Down: f.down, Up: f.up} }, size, up)
	})
}

// ---- 应用 ----

func appsWord() string { return i18n.T("应用", "Apps") }

// shownApps are the apps of the group shown, or all.
func (u *UI) shownApps() []AppRate { return u.shownFlow().apps }

// quietWord is what a list says while it has nothing.
func (u *UI) quietWord(all, one string) func() string {
	return func() string {
		if rid := u.focused(); rid != "" {
			return fmt.Sprintf(one, u.route(rid).Name)
		}
		return all
	}
}

func (u *UI) noApps() func() string {
	return u.quietWord(i18n.T("现在没有经过 Bowel 的连接", "No connections through Bowel right now"), i18n.T("「%s」现在没有连接", "%s has no connections right now"))
}

// watchFoot is a watching cell's last line: how many, and the way to all.
func (u *UI) watchFoot(p *pal, say func() string, col func() s.Color, more string, do func()) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Margin(6, 0, 0, 0)).Children(func() {
		ui.Text(say).Style(s.FontSize(textMeta), s.TextColor(col), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		link(p, more, do)
	})
}

func (u *UI) openAllConns() {
	u.act.showAllConns()
	u.page.Set("activity")
}

// appsWatch is 应用 on the board: the busiest, in their group's color.
func (u *UI) appsWatch(p *pal, box ui.Rect) {
	n := min(5, max(2, int((box.H-78)/26)))
	pad(14).Style(s.Padding(14, paneX, 14, paneX)).Children(func() {
		boardKicker(p, "apps", appsWord(), false)
		ui.Column().Style(s.Margin(6, 0, 0, 0), s.Grow(1), s.MinHeight(0), s.Overflow(s.ClipY)).Children(func() {
			ui.Show(func() bool { return len(u.shownApps()) == 0 }, func() {
				ui.Text(u.noApps()).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Padding(6, 0))
			})
			u.appRows(func() []AppRate { a := u.shownApps(); return a[:min(len(a), n)] }, func(app string, a func() AppRate) {
				ui.Row().Key(app).Style(s.Gap(8), s.Height(26), s.NoShrink(true), s.Align(s.Center), ui.Animate(&ui.Transition{Animation: motion, Position: true})).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(p.r(radiusTag)), s.NoShrink(true), s.Background(func() s.Color { return p.routeColor(u.toldApart(a().Route)) }))
					u.share(appMatch{app}, "app:"+app, func() ui.Element {
						return ui.Text(app).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.NoShrink(true), s.MaxWidth(130))
					})
					ui.Text(func() string { return a().Host }).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0))
					u.share(rateMatch{app}, "rate:"+app, func() ui.Element {
						return ui.Text(func() string { return fmtRate(a().Down) }).Style(s.FontSize(textMeta), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(p.ink), s.NoWrap(true), s.NoShrink(true))
					})
				})
			})
		})
		u.watchFoot(p, func() string { return fmt.Sprintf(i18n.T("%d 个连接", "%d connections"), u.shownFlow().conns) }, fixedColor(p.mute), i18n.T("全部 →", "All →"), u.openAllConns)
	})
}

// appsWatchOpen is 应用 open; an app leads to its connections in 活动.
func (u *UI) appsWatchOpen(p *pal) {
	u.detailHead(p, "apps", appsWord(), func() {
		detailTitle(p, i18n.T("正在使用网络的应用", "Apps using the network"))
	}, func() {
		btn(p, i18n.T("在活动中查看 →", "View in Activity →")).OnClick(u.openAllConns)
	})
	ui.ScrollView().Key("apps-x").Style(s.Grow(1), s.Padding(6, paneX, 18, paneX)).Children(func() {
		u.appsTable(p, u.shownApps)
		ui.Show(func() bool { return len(u.shownApps()) == 0 }, func() {
			ui.Text(u.noApps()).Style(s.FontSize(textBody), s.TextColor(p.mute), s.Padding(20, 0))
		})
	})
}

func (u *UI) appsWatchCompact(p *pal, v string, box ui.Rect) {
	top := func() AppRate {
		if a := u.shownApps(); len(a) > 0 {
			return a[0]
		}
		return AppRate{}
	}
	u.compactWith(p, v, "apps", appsWord(), nil, func(size float32) {
		ui.DynamicOn(func() string { return top().App }, func(app string) {
			if app == "" {
				ui.Text(i18n.T("没有连接", "None")).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(p.mute), s.NoWrap(true))
				return
			}
			u.share(appMatch{app}, "app:"+app, func() ui.Element {
				return disp(ui.Text(app), p).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
		})
	}, nil, func() string {
		f := u.shownFlow()
		n := fmt.Sprintf(i18n.T("共 %d 个连接", "%d connections"), f.conns)
		if len(f.apps) == 0 {
			return n
		}
		return fmtRate(top().Down) + " · " + n
	}, func() {
		n := max(1, int((box.H-100)/24))
		u.appRows(func() []AppRate {
			a := u.shownApps()
			return a[min(1, len(a)):min(len(a), n+1)]
		}, func(app string, a func() AppRate) {
			ui.Row().Key(app).Style(s.Gap(8), s.MinWidth(0)).Children(func() {
				u.share(appMatch{app}, "app:"+app, func() ui.Element {
					return ui.Text(app).Style(s.FontSize(textMeta), s.TextColor(p.ink2), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				})
				u.share(rateMatch{app}, "rate:"+app, func() ui.Element {
					return ui.Text(func() string { return fmtRate(a().Down) }).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
				})
			})
		})
	})
}

// ---- 最近事件 ----

func notesWord() string { return i18n.T("最近事件", "Recent events") }

// waysWord is takeoverWay's answer in words.
func waysWord(w string) string {
	switch w {
	case "sys", "tun":
		return wayWord(w)
	case "both":
		return wayWord("sys") + " + " + wayWord("tun")
	}
	return ""
}

// noteWords is note n in words: what happened, and to what.
func (u *UI) noteWords(n Note) (what, where string) {
	name := ""
	if n.Route != "" {
		name = u.route(n.Route).Name
	}
	join := func(a, b string) string {
		if a == "" || b == "" {
			return a + b
		}
		return a + " · " + b
	}
	switch n.Kind {
	case noteFail:
		return fmt.Sprintf(i18n.T("%s 连接失败", "%s failed"), n.Name), join(n.From, name)
	case noteSwitch:
		why := fmt.Sprintf(i18n.T("自动，原来是 %s", "automatic, was %s"), n.From)
		if n.Bad {
			why = fmt.Sprintf(i18n.T("自动，%s 没有响应", "automatic, %s didn't answer"), n.From)
		}
		return fmt.Sprintf(i18n.T("切换到 %s", "Switched to %s"), n.Name), join(name, why)
	case noteNode:
		return fmt.Sprintf(i18n.T("选定 %s", "Chose %s"), n.Name), name
	case notePolicy:
		word := n.Name
		for _, t := range policyTypes("") {
			if t[0] == n.Name {
				word = t[1]
			}
		}
		if n.Name == "follow" {
			word = followWord()
		}
		return fmt.Sprintf(i18n.T("策略改为%s", "Strategy: %s"), word), name
	case noteLock:
		if n.On {
			return i18n.T("锁定出口", "Exit locked"), name
		}
		return i18n.T("取消出口锁定", "Exit unlocked"), name
	case noteMode:
		return fmt.Sprintf(i18n.T("切换到%s模式", "%s mode"), modeWord(n.Name)), modeTip(n.Name)
	case noteTakeover:
		switch {
		case !n.On:
			return i18n.T("停止接管", "Takeover off"), i18n.T("所有应用直接连接", "every app connects directly")
		case n.From != "":
			return i18n.T("更改接管方式", "Takeover changed"), waysWord(n.Name)
		}
		return i18n.T("开始接管", "Takeover on"), waysWord(n.Name)
	case noteProvider:
		if n.Bad {
			return fmt.Sprintf(i18n.T("%s 更新失败", "%s: update failed"), n.Name), n.From
		}
		var parts []string
		if n.Added > 0 {
			parts = append(parts, fmt.Sprintf(i18n.T("新增 %d 个节点", "%d nodes added"), n.Added))
		}
		if n.Removed > 0 {
			parts = append(parts, fmt.Sprintf(i18n.T("移除 %d 个", "%d removed"), n.Removed))
		}
		return fmt.Sprintf(i18n.T("%s 已更新", "%s updated"), n.Name), strings.Join(parts, i18n.T("，", ", "))
	}
	return n.Kind, name
}

// shownNotes are the events of the group shown, or all.
func (u *UI) shownNotes() []Note {
	all := u.tick.Get().Notes
	rid := u.focused()
	if rid == "" {
		return all
	}
	var out []Note
	for _, n := range all {
		if n.Route == rid {
			out = append(out, n)
		}
	}
	return out
}

func (u *UI) noNotes() func() string {
	return u.quietWord(i18n.T("最近没有事件", "Nothing lately"), i18n.T("「%s」最近没有事件", "Nothing lately for %s"))
}

func noteKey(n Note) string {
	return fmt.Sprint(n.Time.UnixNano(), n.Kind, n.Route, n.Name)
}

func noteCol(p *pal, n Note) s.Color {
	switch {
	case n.Kind == noteSwitch:
		return p.warn
	case n.Bad:
		return p.signal
	}
	return p.faint
}

// noteLine is an event: when, what, and to what.
func (u *UI) noteLine(p *pal, st *ui.Store[Note], h float32) {
	what := func() string { w, _ := u.noteWords(st.Get()); return w }
	where := func() string { _, w := u.noteWords(st.Get()); return w }
	ui.Row().Style(s.Gap(8), s.Height(h), s.NoShrink(true), s.Align(s.Center), s.Enter(s.Y(-4)), eventEnter).Tooltip(func() string { return what() + "\n" + where() }).Children(func() {
		ui.Text(func() string { return st.Get().Time.Format("15:04") }).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute), s.NoWrap(true), s.NoShrink(true))
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(p.r(radiusTag)), s.NoShrink(true), s.Background(func() s.Color { return noteCol(p, st.Get()) }))
		ui.Text(what).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(60))
		ui.Text(where).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.Grow(1), s.Shrink(4), s.MinWidth(0))
	})
}

func (u *UI) noteLines(p *pal, n int, h float32) {
	ui.Show(func() bool { return len(u.shownNotes()) == 0 }, func() {
		ui.Text(u.noNotes()).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Padding(6, 0))
	})
	ui.ForStore(func() []Note { a := u.shownNotes(); return a[:min(len(a), n)] }, noteKey, func(st *ui.Store[Note]) { u.noteLine(p, st, h) })
}

func (u *UI) failedSay() string {
	return fmt.Sprintf(i18n.T("10 分钟内 %d 个连接失败", "%d failed in 10 minutes"), u.shownFlow().failed)
}

func (u *UI) failedCol(p *pal) func() s.Color {
	return func() s.Color {
		if u.shownFlow().failed > 0 {
			return p.signal
		}
		return p.mute
	}
}

// notesWatch is 最近事件 on the board: what failed, and what changed, by
// itself or by hand. Every connection is 活动's.
func (u *UI) notesWatch(p *pal, box ui.Rect) {
	n := min(6, max(2, int((box.H-78)/26)))
	pad(14).Style(s.Padding(14, paneX, 14, paneX)).Children(func() {
		boardKicker(p, "events", notesWord(), false)
		ui.Column().Style(s.Margin(6, 0, 0, 0), s.Grow(1), s.MinHeight(0), s.Overflow(s.ClipY)).Children(func() { u.noteLines(p, n, 26) })
		u.watchFoot(p, u.failedSay, u.failedCol(p), i18n.T("全部连接 →", "All connections →"), u.openAllConns)
	})
}

// notesOpen is 最近事件 open: the events, or every connection as it comes,
// which can be held still.
func (u *UI) notesOpen(p *pal) {
	all := u.home.evAll
	u.detailHead(p, "events", notesWord(), func() {
		ui.Row().Children(func() {
			actSeg(p, all, []string{i18n.T("重要事件", "What matters"), i18n.T("全部连接", "All connections")})
		})
	}, nil)
	ui.DynamicOn(all.Get, func(which int) {
		ui.ScrollView().Key("events-x").Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, paneX)).Children(func() {
			if which == 0 {
				u.noteLines(p, maxNotes, 30)
				return
			}
			ui.Column().Style(s.Gap(7)).Children(func() { u.eventLines(p, -1, false) })
		})
		ui.Column().Style(s.Padding(0, paneX, 14, paneX), s.NoShrink(true)).Children(func() {
			if which == 1 {
				u.eventsFoot(p, false)
				return
			}
			u.watchFoot(p, u.failedSay, u.failedCol(p), i18n.T("在活动中查看 →", "View in Activity →"), u.openAllConns)
		})
	})
}

func (u *UI) notesCompact(p *pal, v string, box ui.Rect) {
	top := func() (Note, bool) {
		if a := u.shownNotes(); len(a) > 0 {
			return a[0], true
		}
		return Note{}, false
	}
	u.compactWith(p, v, "events", notesWord(), nil, func(size float32) {
		ui.Text(func() string {
			if n, ok := top(); ok {
				w, _ := u.noteWords(n)
				return w
			}
			return i18n.T("没有事件", "None")
		}).Style(s.FontSize(min(size, 17)), s.FontWeight(600), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.TextColor(func() s.Color {
			if n, ok := top(); ok && n.Kind == noteFail {
				return p.signal
			}
			return p.ink
		}))
	}, nil, func() string {
		n, ok := top()
		if !ok {
			return ""
		}
		_, w := u.noteWords(n)
		return w
	}, func() {
		n := max(1, int((box.H-100)/24))
		ui.ForStore(func() []Note {
			a := u.shownNotes()
			return a[min(1, len(a)):min(len(a), n+1)]
		}, noteKey, func(st *ui.Store[Note]) {
			ui.Text(func() string { w, _ := u.noteWords(st.Get()); return w }).Style(s.FontSize(textMeta), s.TextColor(p.ink2), s.SingleLine(true))
		})
	})
}

// ---- 线路 ----

func linesWord() string { return i18n.T("线路", "Lines") }

// mapSay is what the lines on the map say together.
func (u *UI) mapSay(full bool) string {
	sn := u.snap.Get()
	none := i18n.T("所有流量直接连接，不经过节点", "All traffic connects directly, through no node")
	n := 0
	for _, a := range u.mapArcs(false) {
		if a.live {
			n++
		}
	}
	switch {
	case !sn.Takeover.On:
		return i18n.T("未接管，所有应用直接连接", "Not taken over: every app connects directly")
	case n == 0 && sn.Mode != "direct" && len(sn.Nodes) == 0:
		return i18n.T("还没有节点，流量正在直连", "No nodes yet; traffic is going direct")
	case n == 0:
		return none
	case !full:
		return fmt.Sprintf(i18n.T("%d 条线路", "%d lines"), n)
	}
	return fmt.Sprintf(i18n.T("%d 条线路 · 线越粗流量越大", "%d lines · the thicker, the more traffic"), n)
}

// mapCaption is the map's name and what its lines say, at the top left; or
// the group shown alone, a press on which shows all of them again.
func (u *UI) mapCaption(p *pal, box ui.Rect, ground s.Color) ui.Element {
	return ui.Row().Key("map-caption").Style(s.Position(s.Absolute), s.Left(paneX), s.Top(14), s.MaxWidth(box.W-2*paneX), s.Height(20), s.Background(ground.Alpha(.8)), s.Radius(p.r(radiusTag)), s.Gap(12), s.Align(s.Center)).Children(func() {
		cellKicker(p, "map", linesWord()).Style(s.NoShrink(true))
		type only struct{ rid, name string }
		ui.DynamicOn(func() only {
			if rid := u.focused(); rid != "" {
				return only{rid, u.route(rid).Name}
			}
			return only{}
		}, func(o only) {
			if o.rid == "" {
				if box.W >= 260 {
					ui.Text(func() string { return u.mapSay(box.W >= 420 && box.H >= 170) }).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				}
				return
			}
			word := fmt.Sprintf(i18n.T("仅显示 %s", "Only %s"), o.name)
			ui.ButtonBase().Key("unfocus").Style(s.Direction(s.Horizontal), s.Gap(6), s.Height(20), s.Padding(0, 8), s.Align(s.Center), s.Radius(p.r(radiusCard)), s.Background(p.sheet), s.BorderWidth(1), s.BorderColor(p.hair), s.Shrink(1), s.MinWidth(0),
				s.Hover(s.Background(p.card))).
				Label(word + i18n.T("，显示全部分组", ", show every group")).Tooltip(i18n.T("显示全部分组", "Show every group")).OnClick(func() { u.home.focus.Set("") }).Children(func() {
				swatch(p.routeColor(o.rid), 7).Style(s.NoShrink(true))
				ui.Text(word+" ×").Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
		})
	})
}

// youPlace is where you are, in a word, "" while it isn't known.
func (u *UI) youPlace() string {
	if y := u.snap.Peek().You; y != nil && y.Place != nil {
		return placeName(NodeView{Where: *y})
	}
	return ""
}

// toldApart is the group whose color group rid's traffic has: its own in
// the rules' mode, or what all that is no locked group's shares.
func (u *UI) toldApart(rid string) string {
	sn := u.snap.Get()
	switch {
	case !u.hasRoutesTab() || sn.Mode == "rule" || sn.route(rid).Locked:
		return rid
	case sn.Mode == "direct":
		return directRoute
	}
	return routes.Default
}

// unsortedBar is the id, no group's, of what barColors knows no group for.
const unsortedBar = ""

// barColors are the groups the bars of a second stack, from the bottom up,
// and the color of each. On 总控 the group shown alone is at the bottom and
// the rest are faint; where the groups are not told apart, what is no
// locked group's is one color.
func (u *UI) barColors(p *pal, t Tick) ([]string, func(string) s.Color, map[string]int64) {
	order := []string{directRoute, "dev", "ai", routes.Default, "media"}
	for _, r := range u.snap.Peek().Routes {
		if !slices.Contains(order, r.ID) {
			order = append(order, r.ID)
		}
	}
	// What no group is known for goes on top, in grey, so that a bar is as
	// tall as the speed says.
	colorOf := func(id string, a float32) s.Color {
		if id == unsortedBar {
			return p.faint.Alpha(a)
		}
		return p.routeColor(id).Alpha(a)
	}
	col := func(id string) s.Color { return colorOf(id, .85) }
	sorted := func() map[string]int64 {
		by, left := maps.Clone(t.ByRoute), t.Down
		for _, v := range t.ByRoute {
			left -= v
		}
		if left > 0 {
			if by == nil {
				by = map[string]int64{}
			}
			by[unsortedBar] = left
		}
		return by
	}
	if !u.hasRoutesTab() {
		return append(order, unsortedBar), col, sorted()
	}
	if mode := u.snap.Peek().Mode; mode != "rule" {
		rest := routes.Default
		if mode == "direct" {
			rest = directRoute
		}
		by, left := map[string]int64{}, t.Down
		for _, r := range u.snap.Peek().Routes {
			if r.Locked {
				by[r.ID] = t.ByRoute[r.ID]
				left -= t.ByRoute[r.ID]
			}
		}
		by[rest] += max(0, left)
		return order, col, by
	}
	order = append(order, unsortedBar)
	if one := ui.Untrack(u.focused); one != "" {
		order = append([]string{one}, slices.DeleteFunc(order, func(id string) bool { return id == one })...)
		return order, func(id string) s.Color {
			if id != one {
				return colorOf(id, .18)
			}
			return colorOf(id, .9)
		}, sorted()
	}
	return order, col, sorted()
}
