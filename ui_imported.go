package main

// What the interface shows of a provider's own routing: the row's offer, and
// the 路由组 page in its place. Which member a select group is on is the
// user's to change; everything else about the groups is the config's.

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// importedGroup is the group of an imported config behind route r. Read in
// a binding, it follows the snapshot; importedGroupNow does not.
func (u *UI) importedGroup(r RouteView) (GroupView, bool) {
	return importedIn(u.snap.Get().config(), r)
}

func (u *UI) importedGroupNow(r RouteView) (GroupView, bool) {
	return importedIn(u.snap.Peek().config(), r)
}

func importedIn(im *ImportedView, r RouteView) (GroupView, bool) {
	if im == nil || r.Group == "" {
		return GroupView{}, false
	}
	for _, g := range im.Groups {
		if g.Name == r.Group {
			return g, true
		}
	}
	return GroupView{}, false
}

// groupKindWord is what a kind of group does, in words.
func groupKindWord(kind string) string {
	switch kind {
	case "select":
		return i18n.T("手动选择", "Manual")
	case "url-test":
		return i18n.T("自动最快", "Fastest")
	case "fallback":
		return i18n.T("顺序备用", "Fallback")
	case "load-balance":
		return i18n.T("负载均衡", "Load balance")
	case "smart":
		return i18n.T("智能选路", "Smart")
	}
	return kind
}

// provRouting is the line about the routing a config brings: why it can't
// be used, if it can't. How it is used is chosen in the provider's 更多;
// with lines, where there is none, a line says it, with the way to change it.
func (u *UI) provRouting(p *pal, pv ProviderView, lines bool) {
	r := pv.Routing
	if r.Problem != "" {
		ui.Text(i18n.T("带路由组，但不能使用：", "Has route groups that can't be used: ")+r.Problem).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.MaxLines(2))
		if name := r.NeedsFile; name != "" && pv.Enabled {
			// The one problem a file settles: it is added under the name
			// the config has for it.
			ui.Row().Children(func() {
				link(p, i18n.T("选择文件…", "Choose file…"), func() {
					if u.app != nil && !u.pending("add") {
						u.do(func() error { return u.app.addProviderFileAs(bg(), name) })
					}
				}).Key("file")
			})
		}
		return
	}
	if r.Groups == 0 || !pv.Enabled {
		return
	}
	id := pv.ID
	if r.Remote > 0 && !r.InUse {
		// Otherwise a config whose nodes are all its subscriptions' looks
		// like one that brought none.
		ui.Textf(i18n.T("这份配置自带 %d 个订阅，里面的节点在使用之后才由内核下载", "This config brings %d subscriptions of its own; the core downloads their nodes once it is in use"), r.Remote).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.MaxLines(2))
	}
	if !lines {
		return
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		if r.InUse {
			ui.Textf(i18n.T("自带 %d 个路由组、%d 条规则 · %s", "%d route groups and %d rules of its own · %s"), r.Groups, r.Rules, useNow(r)).Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(p.ink), s.Shrink(1), s.MinWidth(0))
		} else {
			ui.Textf(i18n.T("这份配置带 %d 个路由组、%d 条规则", "This config has %d route groups and %d rules"), r.Groups, r.Rules).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Shrink(1), s.MinWidth(0))
		}
		btn(p, useWord()+"…").Key("use").Style(s.NoShrink(true)).OnClick(func() { u.provUseOpen(id, false) })
	})
}

// provDialers is the row's line about its nodes that cannot connect: each
// is to reach its server through a proxy or group (`dialer-proxy`) that the
// routing in use doesn't have. A config's own nodes and groups are there
// only while its routing is in use, which is then what the line says to do.
func provDialers(p *pal, pv ProviderView, nodes []NodeView) {
	var through []string
	n := 0
	for _, node := range nodes {
		if via := node.MissingDialer; via != "" {
			n++
			if !slices.Contains(through, via) {
				through = append(through, via)
			}
		}
	}
	if n == 0 {
		return
	}
	names := strings.Join(through[:min(len(through), 3)], i18n.T("、", ", "))
	if len(through) > 3 {
		names += i18n.T(" 等", " and more")
	}
	text := fmt.Sprintf(i18n.T("%d 个节点要经「%s」连接，现在的路由里没有这个名字，所以连不上", "%d nodes connect through %s, which the routing in use doesn't have, so they can't connect"), n, names)
	if r := pv.Routing; r.Groups > 0 && r.Problem == "" && !r.InUse {
		text = fmt.Sprintf(i18n.T("%d 个节点要经这份配置里的「%s」连接，只有使用这份配置的路由时才能连上", "%d nodes connect through %s of this config, and only work while this config's routing is in use"), n, names)
	}
	ui.Text(text).Style(s.FontSize(textMeta), s.TextColor(p.signal), s.MaxLines(2))
}

func (u *UI) useRouting(id string) {
	if u.app != nil {
		u.do(func() error { return u.app.setImportedRouting(id) })
	}
}

// useRoutingWithMine uses provider id's routing under the user's own.
func (u *UI) useRoutingWithMine(id string) {
	if u.app != nil {
		u.do(func() error { return u.app.setRouting(id, true) })
	}
}

// link is a word to press inside a line of text.
func link(p *pal, label string, click func()) ui.Element {
	b := ui.ButtonBase().Group().Label(label).OnClick(click)
	return b.Children(func() {
		ui.Text(label).Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(p.ink), s.NoWrap(true))
	})
}

// importedDNSFill offers to copy the config's DNS servers, policy, fake-ip
// filter and hosts into the settings: once, on request, and after saying
// what it replaces. They are settings from then on. The config's DNS is
// never followed as it changes: how names resolve goes with how traffic is
// taken over, and an update must not change it unseen.
func (u *UI) importedDNSFill(p *pal, im *ImportedView) {
	st := &u.routes
	sep := i18n.T("、", ", ")
	ui.Column().Key("dns-fill").Style(s.Gap(4), s.Padding(0, 26, 12, 26)).Children(func() {
		ui.Show(st.fillDNS, func() {
			ui.Textf(i18n.T("将用这份配置的 %s 替换「设置 › DNS」里对应的几项，其余不动；DNS 模式、监听和劫持仍按 Bowel 的。之后订阅更新不会再改它们。", "The config's %s will replace the same entries in Settings › DNS; nothing else changes, and the DNS mode, listener and hijack stay Bowel's. Later updates of the config won't change them."), strings.Join(im.DNSFill, sep)).Style(s.FontSize(textMeta), s.TextColor(p.ink))
			if n := len(im.DNSSkipped); n > 0 {
				shown := im.DNSSkipped
				more := ""
				if n > 4 {
					shown, more = shown[:4], i18n.T(" 等", " and more")
				}
				ui.Textf(i18n.T("有 %d 项填不进去，会跳过：%s", "%d entries can't be held and are skipped: %s"), n, strings.Join(shown, sep)+more).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.MaxLines(2))
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				btn(p, i18n.T("确认填入", "Copy them")).Key("fill").OnClick(func() {
					st.fillDNS.Set(false)
					if u.app == nil {
						return
					}
					go func() {
						took, err := u.app.fillImportedDNS()
						if err != nil {
							u.toast(err.Error())
							return
						}
						u.toast(fmt.Sprintf(i18n.T("已填入 %s，可以在「设置 › DNS」里修改", "Copied %s; change them in Settings › DNS"), strings.Join(took, i18n.T("、", ", "))))
					}()
				})
				link(p, i18n.T("取消", "Cancel"), func() { st.fillDNS.Set(false) }).Key("cancel")
			})
		}, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(i18n.T("其中的 DNS 服务器、域名策略和 hosts 可以一次性填进 Bowel 的设置。", "Its DNS servers, nameserver policy and hosts can be copied into Bowel's settings, once.")).Style(s.FontSize(textMeta), s.TextColor(p.mute))
				link(p, i18n.T("把其中的 DNS 填入设置…", "Copy its DNS into settings…"), func() { st.fillDNS.Set(true) }).Key("ask")
			})
		})
	})
}

// importedItem is a group of the imported config that is no route, only
// what other groups point at, in the routes cell's list.
func (u *UI) importedItem(p *pal, g GroupView, on bool) {
	b := ui.ButtonBase().Key(g.Name).Style(s.Direction(s.Vertical), s.Gap(2), s.Padding(8, 10), s.Radius(p.r(radiusBox)), s.Align(s.Stretch))
	if on {
		b.Style(s.Background(p.hair2))
	} else {
		b.Style(s.Hover(s.Background(p.hover)))
	}
	name := g.Name
	b.OnClick(func() { u.openGroup("g:" + name) }).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			col := p.hair
			if g.Route != "" {
				col = p.routeColor(g.Route)
			}
			swatch(col, 9).Style(s.NoShrink(true))
			ui.Text(g.Name).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
		ui.Text(func() string { return groupKindWord(g.Kind) + " · " + u.groupNowWord(g) }).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.Margin(0, 0, 0, 17))
	})
}

// groupNowWord is what a group is on, by the name people read. Read in a
// binding, it follows the nodes.
func (u *UI) groupNowWord(g GroupView) string {
	if g.SmartAuto {
		if g.ActiveNode != "" {
			if n, ok := u.node(g.ActiveNode); ok {
				if n.Tested && n.Delay > 0 {
					return fmt.Sprintf("%s · %d ms", n.Display, n.Delay)
				}
				return n.Display
			}
			return display(g.ActiveNode)
		}
		if g.BestDelay > 0 {
			return fmt.Sprintf(i18n.T("最快 %s · %d ms", "Best %s · %d ms"), display(g.BestNode), g.BestDelay)
		}
		return i18n.T("自动选路", "Auto")
	}
	if n, ok := u.node(g.Exit); ok {
		return n.Display
	}
	if g.Exit != "" {
		return display(g.Exit)
	}
	if g.Now != "" {
		return g.Now
	}
	return "—"
}

func (u *UI) importedGroupDetail(p *pal, g GroupView) {
	ui.Column().Style(s.Gap(3), s.Padding(2, 0, 12, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(g.Name).Style(s.FontSize(textTitle), s.FontWeight(600), s.TextColor(p.ink), s.MaxLines(2), s.Grow(1), s.Basis(0), s.MinWidth(0))
			if u.app != nil && (g.Kind == "smart" || g.Kind == "url-test" || g.Kind == "fallback" || g.Kind == "load-balance") {
				busy := func() bool { return u.pending("testgroup:" + g.Name) }
				busyButton(p, i18n.T("测速", "Test"), i18n.T("测速中…", "Testing…"), ctlPlain, ctlS, busy).Key("test-group-" + g.Name).OnClick(func() {
					u.do(func() error { return u.app.testGroupDelay(g.Name) })
				})
			}
		})
		what := groupKindWord(g.Kind)
		if g.Kind == "smart" && g.UseLightGBM {
			what += " · LightGBM"
		}
		if g.Rules > 0 {
			what += fmt.Sprintf(i18n.T(" · %d 条规则指向这里", " · %d rules point here"), g.Rules)
		} else {
			what += i18n.T(" · 没有规则直接指向这里", " · no rule points here directly")
		}
		if g.Kind == "smart" {
			if g.TestedCount > 0 {
				what += fmt.Sprintf(i18n.T(" · 可用 %d/%d", " · %d/%d alive"), g.AliveCount, g.TestedCount)
			}
			if g.Fixed != "" {
				what += i18n.T(" · 已固定", " · pinned")
			} else if g.ActiveNode != "" {
				what += i18n.T(" · 当前流量：", " · live: ") + display(g.ActiveNode)
			} else if g.BestDelay > 0 {
				what += fmt.Sprintf(i18n.T(" · 最快 %d ms", " · best %d ms"), g.BestDelay)
			}
		} else if !g.Selectable {
			what += i18n.T(" · 由内核自己选择", " · the core chooses by itself")
		}
		ui.Text(what).Style(s.FontSize(textMeta), s.TextColor(p.mute))
	})
	u.groupMembers(p, g)
}

// groupMembers lists what g can point at, in the config's order. g is the
// group as the list is made: its caller makes it anew as g changes.
func (u *UI) groupMembers(p *pal, g GroupView) {
	group := g.Name
	// A config can list a node twice: each row needs a key of its own, or
	// a click on one goes to the other.
	times := map[string]int{}
	for _, m := range g.Members {
		member := m.Name
		chosen := g.Now == member
		times[member]++
		b := ui.ButtonBase().Key(fmt.Sprint(member, "#", times[member])).Style(s.Direction(s.Horizontal), s.Gap(8), s.Padding(6, 10), s.Radius(p.r(radiusInner)), s.Align(s.Center))
		if g.Selectable {
			b.Style(s.Hover(s.Background(p.hover)))
		}
		if g.Selectable && !chosen {
			b.OnClick(func() {
				if u.app != nil {
					u.do(func() error { return u.app.selectMember(group, member) })
				}
			})
		}
		b.Children(func() {
			mark := " "
			if chosen {
				mark = "✓"
			} else if g.SmartAuto && g.ActiveNode != "" && (m.Node == g.ActiveNode || member == display(g.ActiveNode)) {
				mark = "●"
			}
			ui.Text(mark).Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(p.ink), s.Width(12), s.NoShrink(true))
			n, isNode := u.nodeNow(m.Node)
			title := func() {
				t := display(member)
				if isNode {
					t = n.Display
				}
				// It shimmers while the core switches the group to it.
				ui.DynamicOn(func() bool { return chosen && u.pending("group:"+group) }, func(busy bool) {
					shimmer(ui.Text(t).Style(s.FontSize(textBody), s.FontWeight(s.Weight(ifw(chosen))), s.TextColor(p.ink), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0)), busy, p)
				})
			}
			if isNode {
				flagged(p, n, textBody, title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			} else {
				ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(title)
			}
			if m.Group {
				ui.Text(i18n.T("路由组", "Route group")).Style(s.FontSize(textLabel), s.TextColor(p.mute), s.NoWrap(true), s.NoShrink(true))
			}
			if p.timedOut(m.Delay, m.Tested) {
				failTag(p, fmtMs(m.Delay, m.Tested), 10.5)
			} else {
				ui.Text(fmtMs(m.Delay, m.Tested)).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(delayColor(p, m.Delay, m.Tested)), s.NoWrap(true), s.NoShrink(true))
			}
		})
	}
}

func ifw(strong bool) int {
	if strong {
		return 600
	}
	return 400
}

// groupPicker takes the place of the node picker for a route that is an
// imported group: made anew as the group changes, its members, the one
// chosen and their delays.
func (u *UI) groupPicker(p *pal, r RouteView) {
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(4, 16, 18, 16)).Children(func() {
		ui.DynamicOn(func() string { g, ok := u.importedGroup(r); return fmt.Sprintf("%v %+v", ok, g) }, func(string) {
			g, ok := u.importedGroupNow(r)
			if !ok {
				return
			}
			if !g.Selectable {
				ui.Textf(i18n.T("这个组是「%s」，由内核自己选择", "This group is %s: the core chooses by itself"), groupKindWord(g.Kind)).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Padding(2, 10, 8, 10))
			}
			u.groupMembers(p, g)
		})
	})
}
