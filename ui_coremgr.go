package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/coremgr"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
)

// coreManagerSection renders core version selection, online release downloads
// (MetaCubeX/mihomo official & vernesong/mihomo Smart), custom local binary
// support, LightGBM Model.bin mounting, and full GeoIP.dat switching.
func (u *UI) coreManagerSection(p *pal) {
	if u.app == nil {
		return
	}
	srcTab := ui.NewSignal(coremgr.SourceSmart)
	snapView := func() CoreMgrView {
		_ = u.snap.Get() // follow app.emit() updates
		return u.app.coreMgrView()
	}

	optGroup(p, i18n.T("内核版本管理", "Core version"), func() {
		optRow(p, i18n.T("当前内核", "Active core"), func() string {
			v := snapView()
			cs := u.snap.Get().Core
			ver := cs.Version
			if ver == "" {
				ver = "—"
			}
			ch := i18n.T("内置原版", "Bundled")
			switch v.Channel {
			case coremgr.ChannelManaged:
				ch = i18n.T("已下载", "Managed")
				if v.ActiveID != "" {
					ch += " · " + v.ActiveID
				}
			case coremgr.ChannelCustom:
				ch = i18n.T("自定义", "Custom")
			}
			tag := i18n.T("官方内核", "Official")
			if v.IsSmart {
				tag = "Smart"
			}
			return fmt.Sprintf("%s · %s · %s", ver, tag, ch)
		}, func() {
			ui.DynamicOn(func() bool { return snapView().Channel != coremgr.ChannelBundled }, func(notBundled bool) {
				if notBundled {
					btn(p, i18n.T("切回内置", "Use bundled")).Key("core-use-bundled").OnClick(func() {
						u.runCoreAction(i18n.T("已切回内置内核", "Switched to bundled core"), func() error {
							return u.app.switchCore(coremgr.ChannelBundled, "")
						})
					})
				}
			})
		})

		optRow(p, i18n.T("指令集变体", "CPU variant"), i18n.T("下载在线内核时选用的 amd64 构建（v1 兼容所有 64 位 CPU，v3 需 AVX2 加速）", "amd64 build used when downloading cores (v1 runs anywhere, v3 uses AVX2)"), func() {
			labels := []string{"v1", "v2", "v3", "compatible"}
			u.optSelect(p, "core-variant", i18n.T("指令集变体", "CPU variant"), coremgr.Variants, labels, func() string {
				if v := u.shownSettings().CoreVariant; v != "" {
					return v
				}
				return "v1"
			}, func(val string) {
				u.setOpt(func(s *settings.Settings) { s.CoreVariant = val })
			})
		})

		optWide(p, i18n.T("自定义本地内核", "Custom core path"), i18n.T("填写本地 mihomo.exe / mihomo-smart.exe 路径，校验通过后切换使用（不随客户端更新被覆盖）", "Path to a local mihomo.exe / mihomo-smart.exe; verified before switching"), func() {
			customInput := u.set.field("core-custom-path")
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Grow(1), style.MinWidth(0)).Children(func() {
				u.optText(p, "core-custom-path", i18n.T("自定义内核路径", "Custom core path"), func() string { return u.shownSettings().CoreCustomPath }, 0, func(val string) {
					v := strings.TrimSpace(val)
					u.setOpt(func(s *settings.Settings) { s.CoreCustomPath = v })
				}, fieldOpts{placeholder: `C:\path\to\mihomo-smart.exe`})
				btn(p, i18n.T("校验并切换", "Verify & use")).Key("core-use-custom").OnClick(func() {
					path := strings.TrimSpace(customInput.text.Peek())
					if path == "" {
						path = strings.TrimSpace(u.shownSettings().CoreCustomPath)
					}
					u.runCoreAction(i18n.T("已切换到自定义内核", "Switched to custom core"), func() error {
						return u.app.switchCore(coremgr.ChannelCustom, path)
					})
				})
			})
		})

		// Installed versions list.
		ui.DynamicOn(func() string {
			v := snapView()
			return fmt.Sprintf("%s|%s|%d", v.Channel, v.ActiveID, len(v.Installed))
		}, func(string) {
			v := ui.Untrack(snapView)
			if len(v.Installed) == 0 {
				optRow(p, i18n.T("已下载版本", "Installed versions"), i18n.T("还没有通过在线管理下载的内核版本", "No downloaded cores yet"), func() {})
				return
			}
			for _, inst := range v.Installed {
				inst := inst
				active := v.Channel == coremgr.ChannelManaged && v.ActiveID == inst.ID
				kind := i18n.T("官方", "Official")
				if inst.IsSmart {
					kind = "Smart"
				}
				title := fmt.Sprintf("%s · %s", inst.Version, kind)
				if inst.Variant != "" {
					title += " (" + inst.Variant + ")"
				}
				desc := fmt.Sprintf("%s · %s", inst.Tag, fmtBytes(inst.Size))
				if active {
					desc += " · " + i18n.T("当前使用中", "Active")
				}
				optRow(p, title, desc, func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						if !active {
							btn(p, i18n.T("切换", "Use")).Key("core-use-" + inst.ID).OnClick(func() {
								u.runCoreAction(i18n.T("已切换内核版本", "Core switched"), func() error {
									return u.app.switchCore(coremgr.ChannelManaged, inst.ID)
								})
							})
							btn(p, i18n.T("删除", "Delete")).Key("core-del-" + inst.ID).OnClick(func() {
								u.runCoreAction(i18n.T("已删除内核版本", "Core deleted"), func() error {
									return u.app.deleteCoreVersion(inst.ID)
								})
							})
						} else {
							ui.Text(i18n.T("使用中", "Active")).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true), style.NoShrink(true))
						}
					})
				})
			}
		})
	})

	optGroup(p, i18n.T("在线下载内核", "Online core releases"), func() {
		optRow(p, i18n.T("内核源", "Source"), i18n.T("切换官方 MetaCubeX/mihomo 或 Smart 分支 vernesong/mihomo（遇到 API 限流时自动回退网页列表）", "Switch between official MetaCubeX/mihomo and vernesong/mihomo Smart (falls back to HTML if rate-limited)"), func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				sources := []string{coremgr.SourceSmart, coremgr.SourceOfficial}
				labels := []string{"Smart (vernesong)", i18n.T("官方 (MetaCubeX)", "Official (MetaCubeX)")}
				u.optSegment(p, "core-rel-source", i18n.T("内核源", "Source"), labels, func() int {
					if srcTab.Get() == coremgr.SourceOfficial {
						return 1
					}
					return 0
				}, func(i int) {
					srcTab.Set(sources[i])
				})
				btn(p, i18n.T("获取列表", "Fetch")).Key("core-fetch-rels").OnClick(func() {
					u.app.fetchCoreReleases(srcTab.Peek())
				})
			})
		})

		ui.DynamicOn(func() string {
			v := snapView()
			src := srcTab.Get()
			return fmt.Sprintf("%s|%s|%s|%s|%d|%s|%d|%d", src, v.Fetching, v.FetchErr, v.DLTag, v.DLPercent, v.DLErr, len(v.Releases[src]), len(v.Installed))
		}, func(string) {
			v := ui.Untrack(snapView)
			src := ui.Untrack(srcTab.Peek)
			if v.Fetching != "" {
				optRow(p, i18n.T("正在拉取版本列表…", "Fetching releases…"), v.Fetching, func() {})
			}
			if v.FetchErr != "" {
				optRow(p, i18n.T("获取失败", "Fetch failed"), v.FetchErr, func() {})
			}
			if v.DLTag != "" {
				optRow(p, fmt.Sprintf(i18n.T("正在下载 %s (%d%%)", "Downloading %s (%d%%)"), v.DLTag, v.DLPercent), v.DLSource, func() {
					btn(p, i18n.T("取消", "Cancel")).Key("core-dl-cancel").OnClick(func() {
						u.app.cancelCoreDownload()
					})
				})
			}
			if v.DLErr != "" {
				optRow(p, i18n.T("下载或切换失败", "Download or switch failed"), v.DLErr, func() {})
			}
			rels := v.Releases[src]
			if len(rels) == 0 && v.Fetching == "" {
				optRow(p, i18n.T("尚未加载列表", "No releases loaded"), i18n.T("点击右上角「获取列表」从 GitHub 拉取最新版本", "Click Fetch above to load releases from GitHub"), func() {})
				return
			}
			for _, rel := range rels {
				rel := rel
				asset, ok := coremgr.PickAsset(rel.Assets, v.Variant)
				if !ok {
					continue
				}
				desc := asset.Name
				if asset.Size > 0 {
					desc += " · " + fmtBytes(asset.Size)
				}
				if !rel.PublishedAt.IsZero() {
					desc += " · " + rel.PublishedAt.Format("2006-01-02")
				}
				title := rel.Tag
				if rel.Prerelease {
					title += " (pre)"
				}
				optRow(p, title, desc, func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						btn(p, i18n.T("下载", "Download")).Key("core-dl-" + rel.Source + "-" + rel.Tag).OnClick(func() {
							u.app.installCoreRelease(rel, v.Variant, false)
						})
						btn(p, i18n.T("下载并切换", "Install & use")).Key("core-du-" + rel.Source + "-" + rel.Tag).OnClick(func() {
							u.app.installCoreRelease(rel, v.Variant, true)
						})
					})
				})
			}
		})
	})

	optGroup(p, i18n.T("Smart 模型与 GeoIP", "Smart model & GeoIP"), func() {
		optRow(p, i18n.T("LightGBM 模型 (Model.bin)", "LightGBM model (Model.bin)"), func() string {
			v := snapView()
			if v.ModelBusy {
				return fmt.Sprintf(i18n.T("正在下载模型… %d%%", "Downloading model… %d%%"), v.ModelPct)
			}
			if v.ModelErr != "" {
				return i18n.T("错误：", "Error: ") + v.ModelErr
			}
			if v.ModelStatus.Ready {
				return fmt.Sprintf(i18n.T("已挂载 %s（%s）", "Mounted %s (%s)"), coremgr.ModelFileName, fmtBytes(v.ModelStatus.Size))
			}
			return i18n.T("Smart 内核会自动从核心目录读取 Model.bin", "Smart core automatically loads Model.bin from its core directory")
		}, func() {
			kinds := []string{coremgr.ModelNone, coremgr.ModelStandard, coremgr.ModelMiddle, coremgr.ModelLarge, coremgr.ModelCustom}
			labels := []string{
				i18n.T("不使用", "None"),
				i18n.T("标准 (Model.bin)", "Standard"),
				i18n.T("中型 (Middle)", "Middle"),
				i18n.T("大型 (Large)", "Large"),
				i18n.T("自定义", "Custom"),
			}
			u.optSelect(p, "smart-model-kind", i18n.T("LightGBM 模型", "LightGBM model"), kinds, labels, func() string {
				if k := u.shownSettings().SmartModel; k != "" {
					return k
				}
				return coremgr.ModelNone
			}, func(k string) {
				if k == coremgr.ModelNone {
					u.runCoreAction(i18n.T("已移除 Model.bin", "Model.bin removed"), func() error {
						return u.app.setSmartModel(coremgr.ModelNone, "", false)
					})
				} else if k == coremgr.ModelCustom {
					u.setOpt(func(s *settings.Settings) { s.SmartModel = coremgr.ModelCustom })
				} else {
					u.runCoreAction(i18n.T("已挂载 Smart 模型", "Smart model mounted"), func() error {
						return u.app.setSmartModel(k, "", true)
					})
				}
			})
		})

		ui.DynamicOn(func() bool { return u.shownSettings().SmartModel == coremgr.ModelCustom }, func(isCustom bool) {
			if !isCustom {
				return
			}
			customModelInput := u.set.field("smart-model-path")
			optWide(p, i18n.T("自定义模型路径", "Custom model path"), i18n.T("本地 Model.bin 文件路径，挂载时复制到内核目录", "Local Model.bin path copied into the core directory"), func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Grow(1), style.MinWidth(0)).Children(func() {
					u.optText(p, "smart-model-path", i18n.T("自定义模型路径", "Custom model path"), func() string { return u.shownSettings().SmartModelPath }, 0, func(val string) {
						v := strings.TrimSpace(val)
						u.setOpt(func(s *settings.Settings) { s.SmartModelPath = v })
					}, fieldOpts{placeholder: `C:\path\to\Model.bin`})
					btn(p, i18n.T("挂载", "Mount")).Key("smart-model-mount").OnClick(func() {
						path := strings.TrimSpace(customModelInput.text.Peek())
						if path == "" {
							path = strings.TrimSpace(u.shownSettings().SmartModelPath)
						}
						u.runCoreAction(i18n.T("已挂载自定义模型", "Custom model mounted"), func() error {
							return u.app.setSmartModel(coremgr.ModelCustom, path, false)
						})
					})
				})
			})
		})

		optRow(p, i18n.T("完整版 GeoIP 数据库", "Full GeoIP database"), func() string {
			v := snapView()
			if v.GeoBusy {
				return i18n.T("正在下载完整 GeoIP.dat…", "Downloading GeoIP.dat…")
			}
			if v.GeoErr != "" {
				return i18n.T("下载失败：", "Failed: ") + v.GeoErr
			}
			if v.FullGeoIP {
				return i18n.T("已启用完整版 geoip.dat（包含 RU 等全部国家码）", "Using full geoip.dat (includes RU and all country codes)")
			}
			return i18n.T("精简版缺失部分国家码（如 GEOIP,RU），导入完整配置时建议开启", "Lite DB lacks some codes (e.g. GEOIP,RU); enable for full configs")
		}, func() {
			ui.DynamicOn(func() bool { return snapView().FullGeoIP }, func(full bool) {
				label := i18n.T("切换并下载完整版", "Enable & download")
				if full {
					label = i18n.T("重新下载完整版", "Re-download full")
				}
				btn(p, label).Key("core-geoip-full").OnClick(func() {
					u.runCoreAction(i18n.T("已更新为完整版 GeoIP.dat", "Updated to full GeoIP.dat"), func() error {
						return u.app.setFullGeoIP(true)
					})
				})
			})
		})
	})
}

func (u *UI) runCoreAction(done string, fn func() error) {
	if u.app == nil {
		return
	}
	go func() {
		err := fn()
		u.settingsUpdate(func() {
			if err != nil {
				u.setToast(err.Error())
			} else if done != "" {
				u.setToast(done)
			}
		})
	}()
}
