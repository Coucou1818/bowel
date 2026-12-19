package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oboo/moho/internal/coremgr"
	"github.com/oboo/moho/internal/geodata"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/nowindow"
	"github.com/oboo/moho/internal/settings"
)

// coreMgrState holds the runtime state for selectable cores, online release
// discovery, Smart LightGBM model downloads, and full GeoIP upgrades.
type coreMgrState struct {
	store *coremgr.Store

	mu          sync.Mutex
	releases    map[string][]coremgr.Release
	fetching    string // "", "official", "smart"
	fetchErr    string
	dlSource    string
	dlTag       string
	dlPercent   int
	dlErr       string
	dlCancel    context.CancelFunc
	modelBusy   bool
	modelPct    int
	modelErr    string
	geoBusy     bool
	geoErr      string
	activeSmart bool
}

// CoreMgrView is the UI-facing snapshot of the core version manager.
type CoreMgrView struct {
	Channel    string
	ActiveID   string
	ActivePath string
	CustomPath string
	Variant    string
	IsSmart    bool
	Installed  []coremgr.Installed

	Fetching string
	FetchErr string
	Releases map[string][]coremgr.Release

	DLSource  string
	DLTag     string
	DLPercent int
	DLErr     string

	ModelKind   string
	ModelCustom string
	ModelStatus coremgr.ModelStatus
	ModelBusy   bool
	ModelPct    int
	ModelErr    string

	FullGeoIP bool
	GeoBusy   bool
	GeoErr    string
}

func (a *App) initCoreMgr(bundled string) {
	a.bundledBin = bundled
	a.cmgr.store = coremgr.New(a.dataDir)
	a.cmgr.releases = map[string][]coremgr.Release{}
	s := a.settings.Get()
	resolved := a.resolveCoreBin(s)
	a.setActiveCoreBin(resolved)
	if s.SmartModel != "" && s.SmartModel != coremgr.ModelNone {
		if err := a.cmgr.store.SyncModel(a.core.Dir, s.SmartModel, s.SmartModelPath); err != nil {
			log.Println("coremgr: sync model on startup:", err)
		}
	}
	go a.detectActiveSmart(resolved)
}

func (a *App) detectActiveSmart(bin string) {
	if bin == "" {
		return
	}
	_, isSmart, err := coremgr.InspectBinary(context.Background(), bin)
	if err == nil {
		a.cmgr.mu.Lock()
		a.cmgr.activeSmart = isSmart
		a.cmgr.mu.Unlock()
		a.emit()
	}
}

func (a *App) activeCoreBin() string {
	a.coreBinMu.RLock()
	defer a.coreBinMu.RUnlock()
	if a.coreBin != "" {
		return a.coreBin
	}
	return a.bundledBin
}

func (a *App) setActiveCoreBin(bin string) {
	a.coreBinMu.Lock()
	a.coreBin = bin
	a.coreBinMu.Unlock()
}

func (a *App) resolveCoreBin(s settings.Settings) string {
	switch s.CoreChannel {
	case coremgr.ChannelManaged:
		if a.cmgr.store != nil && s.CoreVersionID != "" {
			if inst, ok := a.cmgr.store.Get(s.CoreVersionID); ok {
				return inst.Path
			}
		}
	case coremgr.ChannelCustom:
		if p := strings.TrimSpace(s.CoreCustomPath); p != "" && exists(p) {
			return p
		}
	}
	return a.bundledBin
}

func (a *App) isActiveCoreSmart(csVersion string) bool {
	if csVersion != "" {
		return coremgr.IsSmartVersion(csVersion)
	}
	a.cmgr.mu.Lock()
	defer a.cmgr.mu.Unlock()
	return a.cmgr.activeSmart
}

func (a *App) coreMgrView() CoreMgrView {
	s := a.settings.Get()
	ch := s.CoreChannel
	if ch == "" {
		ch = coremgr.ChannelBundled
	}
	variant := s.CoreVariant
	if variant == "" {
		variant = "v1"
	}
	modelKind := s.SmartModel
	if modelKind == "" {
		modelKind = coremgr.ModelNone
	}
	var installed []coremgr.Installed
	var ms coremgr.ModelStatus
	if a.cmgr.store != nil {
		installed = a.cmgr.store.List()
		ms = a.cmgr.store.ModelStatus(a.core.Dir, modelKind, s.SmartModelPath)
	}
	a.cmgr.mu.Lock()
	rels := make(map[string][]coremgr.Release, len(a.cmgr.releases))
	for k, v := range a.cmgr.releases {
		rels[k] = v
	}
	v := CoreMgrView{
		Channel:     ch,
		ActiveID:    s.CoreVersionID,
		ActivePath:  a.activeCoreBin(),
		CustomPath:  s.CoreCustomPath,
		Variant:     variant,
		IsSmart:     a.isActiveCoreSmart(a.core.Status().Version),
		Installed:   installed,
		Fetching:    a.cmgr.fetching,
		FetchErr:    a.cmgr.fetchErr,
		Releases:    rels,
		DLSource:    a.cmgr.dlSource,
		DLTag:       a.cmgr.dlTag,
		DLPercent:   a.cmgr.dlPercent,
		DLErr:       a.cmgr.dlErr,
		ModelKind:   modelKind,
		ModelCustom: s.SmartModelPath,
		ModelStatus: ms,
		ModelBusy:   a.cmgr.modelBusy,
		ModelPct:    a.cmgr.modelPct,
		ModelErr:    a.cmgr.modelErr,
		FullGeoIP:   s.FullGeoIP,
		GeoBusy:     a.cmgr.geoBusy,
		GeoErr:      a.cmgr.geoErr,
	}
	a.cmgr.mu.Unlock()
	return v
}

// checkConfigWithBin validates the generated config against targetBin before
// stopping the running core, so switching from Smart back to Official while
// `type: smart` groups exist fails fast with a clear message.
func (a *App) checkConfigWithBin(targetBin string, s settings.Settings) error {
	cfg, err := a.buildConfig(s, overlayOf(s, a.devEnv()), a.sourceRouting(s))
	if err != nil {
		return err
	}
	tmp := filepath.Join(a.core.Dir, ".check-core.yaml")
	if err := os.WriteFile(tmp, cfg, 0o600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := nowindow.CommandContext(ctx, targetBin, "-t", "-d", a.core.Dir, "-f", tmp)
	if len(a.core.SafePaths) > 0 {
		sep := string(os.PathListSeparator)
		cmd.Env = append(os.Environ(), "SAFE_PATHS="+strings.Join(a.core.SafePaths, sep))
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return fmt.Errorf(i18n.T("目标内核校验当前配置失败（如含 smart 策略组请先切换为 Smart 内核或修改配置）：%s", "Target core rejected the current config (if it uses smart groups, switch to a Smart core or edit the config): %s"), msg)
	}
	return nil
}

// switchCore validates and activates the chosen core ("bundled", "managed", or "custom").
func (a *App) switchCore(channel, idOrPath string) error {
	if a.cmgr.store == nil {
		return errors.New(i18n.T("内核管理器未初始化", "Core manager is not initialized"))
	}
	var target string
	next := a.settings.Get()
	switch channel {
	case "", coremgr.ChannelBundled:
		channel = coremgr.ChannelBundled
		target = a.bundledBin
		next.CoreChannel = coremgr.ChannelBundled
		next.CoreVersionID = ""
	case coremgr.ChannelManaged:
		inst, ok := a.cmgr.store.Get(idOrPath)
		if !ok {
			return fmt.Errorf(i18n.T("找不到已安装的内核版本: %s", "Installed core not found: %s"), idOrPath)
		}
		target = inst.Path
		next.CoreChannel = coremgr.ChannelManaged
		next.CoreVersionID = inst.ID
	case coremgr.ChannelCustom:
		p := strings.TrimSpace(idOrPath)
		if _, _, err := coremgr.InspectBinary(context.Background(), p); err != nil {
			return err
		}
		target = p
		next.CoreChannel = coremgr.ChannelCustom
		next.CoreCustomPath = p
	default:
		return fmt.Errorf(i18n.T("未知的内核渠道: %s", "Unknown core channel: %s"), channel)
	}
	ver, isSmart, err := coremgr.InspectBinary(context.Background(), target)
	if err != nil {
		return err
	}
	if err := a.checkConfigWithBin(target, next); err != nil {
		return err
	}
	if isSmart && next.SmartModel != "" && next.SmartModel != coremgr.ModelNone {
		if err := a.cmgr.store.SyncModel(a.core.Dir, next.SmartModel, next.SmartModelPath); err != nil {
			log.Println("coremgr: sync model:", err)
		}
	}
	if _, err := a.settings.Update(func(s *settings.Settings) {
		s.CoreChannel = next.CoreChannel
		s.CoreVersionID = next.CoreVersionID
		s.CoreCustomPath = next.CoreCustomPath
	}); err != nil {
		return err
	}
	a.setActiveCoreBin(target)
	a.cmgr.mu.Lock()
	a.cmgr.activeSmart = isSmart
	a.cmgr.mu.Unlock()
	a.tunFault.Store(nil)
	a.core.Stop()
	if a.tunWanted(next) && a.tunBin != "" && a.tunBin != target {
		a.core.SetBin(a.tunBin)
	} else {
		a.core.SetBin(target)
	}
	log.Printf("coremgr: switched to %s (%s, smart=%v)", target, ver, isSmart)
	return a.applyConfig()
}

func (a *App) fetchCoreReleases(source string) {
	a.cmgr.mu.Lock()
	if a.cmgr.fetching != "" {
		a.cmgr.mu.Unlock()
		return
	}
	a.cmgr.fetching = source
	a.cmgr.fetchErr = ""
	a.cmgr.mu.Unlock()
	a.emit()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rels, err := coremgr.ListReleases(ctx, a.http, source)
		a.cmgr.mu.Lock()
		a.cmgr.fetching = ""
		if err != nil {
			a.cmgr.fetchErr = err.Error()
		} else {
			a.cmgr.releases[source] = rels
		}
		a.cmgr.mu.Unlock()
		a.emit()
	}()
}

func (a *App) installCoreRelease(rel coremgr.Release, variant string, activate bool) {
	if a.cmgr.store == nil {
		return
	}
	a.cmgr.mu.Lock()
	if a.cmgr.dlCancel != nil {
		a.cmgr.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cmgr.dlSource = rel.Source
	a.cmgr.dlTag = rel.Tag
	a.cmgr.dlPercent = 0
	a.cmgr.dlErr = ""
	a.cmgr.dlCancel = cancel
	a.cmgr.mu.Unlock()
	a.emit()

	go func() {
		defer cancel()
		inst, err := a.cmgr.store.Install(ctx, a.http, rel, variant, func(done, total int64) {
			if total <= 0 {
				return
			}
			pct := min(int(done*100/total), 100)
			a.cmgr.mu.Lock()
			changed := a.cmgr.dlPercent != pct
			a.cmgr.dlPercent = pct
			a.cmgr.mu.Unlock()
			if changed {
				a.emit()
			}
		})
		a.cmgr.mu.Lock()
		a.cmgr.dlCancel = nil
		a.cmgr.dlSource = ""
		a.cmgr.dlTag = ""
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				a.cmgr.dlErr = err.Error()
			}
		} else {
			a.cmgr.dlPercent = 100
		}
		a.cmgr.mu.Unlock()
		if err == nil && activate {
			if swErr := a.switchCore(coremgr.ChannelManaged, inst.ID); swErr != nil {
				a.cmgr.mu.Lock()
				a.cmgr.dlErr = swErr.Error()
				a.cmgr.mu.Unlock()
			}
		}
		a.emit()
	}()
}

func (a *App) cancelCoreDownload() {
	a.cmgr.mu.Lock()
	if a.cmgr.dlCancel != nil {
		a.cmgr.dlCancel()
	}
	a.cmgr.mu.Unlock()
}

func (a *App) deleteCoreVersion(id string) error {
	s := a.settings.Get()
	if s.CoreChannel == coremgr.ChannelManaged && s.CoreVersionID == id {
		return errors.New(i18n.T("无法删除正在使用的内核版本，请先切换到其他版本", "Cannot delete the active core version; switch away first"))
	}
	if err := a.cmgr.store.Delete(id); err != nil {
		return err
	}
	a.emit()
	return nil
}

func (a *App) setSmartModel(kind, customPath string, download bool) error {
	if a.cmgr.store == nil {
		return errors.New(i18n.T("内核管理器未初始化", "Core manager is not initialized"))
	}
	if kind == "" {
		kind = coremgr.ModelNone
	}
	if download && kind != coremgr.ModelNone && kind != coremgr.ModelCustom {
		a.cmgr.mu.Lock()
		if a.cmgr.modelBusy {
			a.cmgr.mu.Unlock()
			return nil
		}
		a.cmgr.modelBusy = true
		a.cmgr.modelPct = 0
		a.cmgr.modelErr = ""
		a.cmgr.mu.Unlock()
		a.emit()
		defer func() {
			a.cmgr.mu.Lock()
			a.cmgr.modelBusy = false
			a.cmgr.mu.Unlock()
			a.emit()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if _, err := a.cmgr.store.DownloadModel(ctx, a.http, kind, func(done, total int64) {
			if total <= 0 {
				return
			}
			pct := min(int(done*100/total), 100)
			a.cmgr.mu.Lock()
			changed := a.cmgr.modelPct != pct
			a.cmgr.modelPct = pct
			a.cmgr.mu.Unlock()
			if changed {
				a.emit()
			}
		}); err != nil {
			a.cmgr.mu.Lock()
			a.cmgr.modelErr = err.Error()
			a.cmgr.mu.Unlock()
			return err
		}
	}
	if err := a.cmgr.store.SyncModel(a.core.Dir, kind, customPath); err != nil {
		a.cmgr.mu.Lock()
		a.cmgr.modelErr = err.Error()
		a.cmgr.mu.Unlock()
		return err
	}
	if _, err := a.settings.Update(func(s *settings.Settings) {
		s.SmartModel = kind
		if kind == coremgr.ModelCustom {
			s.SmartModelPath = strings.TrimSpace(customPath)
		}
	}); err != nil {
		return err
	}
	a.cmgr.mu.Lock()
	a.cmgr.modelErr = ""
	a.cmgr.mu.Unlock()
	if a.isActiveCoreSmart(a.core.Status().Version) {
		a.core.Stop()
		return a.applyConfig()
	}
	a.emit()
	return nil
}

func (a *App) setFullGeoIP(enable bool) error {
	targetURL := coremgr.LiteGeoIPURL
	if enable {
		targetURL = coremgr.FullGeoIPURL
	}
	a.cmgr.mu.Lock()
	if a.cmgr.geoBusy {
		a.cmgr.mu.Unlock()
		return nil
	}
	a.cmgr.geoBusy = true
	a.cmgr.geoErr = ""
	a.cmgr.mu.Unlock()
	a.emit()
	defer func() {
		a.cmgr.mu.Lock()
		a.cmgr.geoBusy = false
		a.cmgr.mu.Unlock()
		a.emit()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := coremgr.DownloadFullGeoIP(ctx, a.http, a.core.Dir, targetURL); err != nil {
		a.cmgr.mu.Lock()
		a.cmgr.geoErr = err.Error()
		a.cmgr.mu.Unlock()
		return err
	}
	if _, err := a.settings.Update(func(s *settings.Settings) {
		s.FullGeoIP = enable
		s.GeoIPURL = targetURL
	}); err != nil {
		return err
	}
	geodata.Use(a.core.Dir)
	return a.applyConfig()
}
