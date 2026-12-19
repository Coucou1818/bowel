// Package coremgr manages selectable mihomo core binaries (official
// MetaCubeX/mihomo releases, vernesong/mihomo Smart releases, and custom
// local executables), Smart LightGBM Model.bin files, and full GeoIP data.
package coremgr

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/oboo/moho/internal/geodata"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/nowindow"
)

const (
	ChannelBundled = "bundled"
	ChannelManaged = "managed"
	ChannelCustom  = "custom"

	RepoOfficial = "MetaCubeX/mihomo"
	RepoSmart    = "vernesong/mihomo"

	SourceOfficial = "official"
	SourceSmart    = "smart"

	FullGeoIPURL = "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.dat"
	LiteGeoIPURL = "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip-lite.dat"

	ModelBaseURL = "https://github.com/vernesong/mihomo/releases/download/LightGBM-Model/"

	ModelNone     = "none"
	ModelStandard = "standard"
	ModelMiddle   = "middle"
	ModelLarge    = "large"
	ModelCustom   = "custom"

	ModelFileName = "Model.bin"
	MetaFileName  = "meta.json"
)

// Variants are the supported CPU instruction-set builds for amd64.
var Variants = []string{"v1", "v2", "v3", "compatible"}

// Asset is one downloadable binary archive of a release.
type Asset struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Size    int64  `json:"size,omitempty"`
	Variant string `json:"variant,omitempty"`
	GoVer   string `json:"goVer,omitempty"`
}

// Release is one mihomo release entry (official or Smart).
type Release struct {
	Source      string    `json:"source"` // official or smart
	Tag         string    `json:"tag"`
	Name        string    `json:"name"`
	PublishedAt time.Time `json:"publishedAt,omitzero"`
	Prerelease  bool      `json:"prerelease,omitempty"`
	Assets      []Asset   `json:"assets"`
}

// Installed describes one managed core installed under <dataDir>/cores/<id>/.
type Installed struct {
	ID          string    `json:"id"`
	Source      string    `json:"source"` // official or smart
	Tag         string    `json:"tag"`
	Version     string    `json:"version"`
	Variant     string    `json:"variant,omitempty"`
	Asset       string    `json:"asset,omitempty"`
	Path        string    `json:"path"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	IsSmart     bool      `json:"isSmart,omitempty"`
	InstalledAt time.Time `json:"installedAt"`
}

// ModelInfo describes one downloadable LightGBM model file for Smart groups.
type ModelInfo struct {
	Kind     string
	FileName string
	URL      string
	Label    string
}

// ModelStatus describes the model currently mounted inside coreDir.
type ModelStatus struct {
	Kind   string
	Path   string
	Size   int64
	Ready  bool
	Cached bool
}

// Models returns the built-in LightGBM model catalog.
func Models() []ModelInfo {
	return []ModelInfo{
		{Kind: ModelStandard, FileName: "Model.bin", URL: ModelBaseURL + "Model.bin", Label: i18n.T("标准版 (Model.bin)", "Standard (Model.bin)")},
		{Kind: ModelMiddle, FileName: "Model-middle.bin", URL: ModelBaseURL + "Model-middle.bin", Label: i18n.T("中型版 (Model-middle.bin)", "Middle (Model-middle.bin)")},
		{Kind: ModelLarge, FileName: "Model-large.bin", URL: ModelBaseURL + "Model-large.bin", Label: i18n.T("大型版 (Model-large.bin)", "Large (Model-large.bin)")},
	}
}

// ModelByKind returns the catalog entry for kind.
func ModelByKind(kind string) (ModelInfo, bool) {
	for _, m := range Models() {
		if m.Kind == kind {
			return m, true
		}
	}
	return ModelInfo{}, false
}

// Store keeps downloaded cores and Smart models inside <dataDir>/cores.
type Store struct {
	dir       string
	modelsDir string
}

// New returns a Store rooted at <dataDir>/cores.
func New(dataDir string) *Store {
	d := filepath.Join(dataDir, "cores")
	return &Store{dir: d, modelsDir: filepath.Join(d, "models")}
}

// Dir is the directory holding installed core versions.
func (s *Store) Dir() string { return s.dir }

// ModelsDir is the directory caching downloaded LightGBM models.
func (s *Store) ModelsDir() string { return s.modelsDir }

func coreBinName() string {
	if runtime.GOOS == "windows" {
		return "mihomo.exe"
	}
	return "mihomo"
}

// BinaryPath returns the executable path for an installed core id.
func (s *Store) BinaryPath(id string) string {
	return filepath.Join(s.dir, id, coreBinName())
}

// ModelCachePath returns the cached path for a catalog model kind.
func (s *Store) ModelCachePath(kind string) string {
	m, ok := ModelByKind(kind)
	if !ok {
		return ""
	}
	return filepath.Join(s.modelsDir, m.FileName)
}

func validID(id string) bool {
	if id == "" || id == "models" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return false
	}
	return filepath.Base(id) == id
}

// List returns all valid installed cores sorted newest first.
func (s *Store) List() []Installed {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	var out []Installed
	for _, e := range entries {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		meta, err := s.readMeta(e.Name())
		if err != nil {
			continue
		}
		bin := s.BinaryPath(e.Name())
		if fi, err := os.Stat(bin); err != nil || fi.IsDir() {
			continue
		}
		meta.Path = bin
		out = append(out, meta)
	}
	slices.SortFunc(out, func(a, b Installed) int {
		if a.InstalledAt.Equal(b.InstalledAt) {
			return strings.Compare(a.ID, b.ID)
		}
		if a.InstalledAt.After(b.InstalledAt) {
			return -1
		}
		return 1
	})
	return out
}

// Get returns the installed core metadata for id.
func (s *Store) Get(id string) (Installed, bool) {
	if !validID(id) {
		return Installed{}, false
	}
	meta, err := s.readMeta(id)
	if err != nil {
		return Installed{}, false
	}
	bin := s.BinaryPath(id)
	if fi, err := os.Stat(bin); err != nil || fi.IsDir() {
		return Installed{}, false
	}
	meta.Path = bin
	return meta, true
}

func (s *Store) readMeta(id string) (Installed, error) {
	b, err := os.ReadFile(filepath.Join(s.dir, id, MetaFileName))
	if err != nil {
		return Installed{}, err
	}
	var m Installed
	if err := json.Unmarshal(b, &m); err != nil {
		return Installed{}, err
	}
	if m.ID == "" {
		m.ID = id
	}
	return m, nil
}

// Delete removes an installed core directory.
func (s *Store) Delete(id string) error {
	if !validID(id) {
		return fmt.Errorf(i18n.T("无效的内核版本 ID: %s", "Invalid core version ID: %s"), id)
	}
	return os.RemoveAll(filepath.Join(s.dir, id))
}

// RepoFor returns the GitHub repository name for source.
func RepoFor(source string) (string, error) {
	switch source {
	case SourceOfficial:
		return RepoOfficial, nil
	case SourceSmart:
		return RepoSmart, nil
	default:
		return "", fmt.Errorf(i18n.T("未知的内核源: %s", "Unknown core source: %s"), source)
	}
}

// IsSmartVersion reports whether a core version string indicates a Smart build.
func IsSmartVersion(version string) bool {
	return strings.Contains(strings.ToLower(version), "smart")
}

// InspectBinary checks that path exists, runs `path -v` with timeout, and
// detects whether the binary is a Smart core build.
func InspectBinary(ctx context.Context, path string) (version string, isSmart bool, err error) {
	if strings.TrimSpace(path) == "" {
		return "", false, errors.New(i18n.T("内核路径不能为空", "Core path cannot be empty"))
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", false, fmt.Errorf(i18n.T("找不到内核文件：%w", "Core file not found: %w"), err)
	}
	if fi.IsDir() {
		return "", false, errors.New(i18n.T("内核路径不能是文件夹", "Core path cannot be a directory"))
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := nowindow.CommandContext(cctx, path, "-v").CombinedOutput()
	if err != nil {
		return "", false, fmt.Errorf(i18n.T("内核无法运行（可能不兼容当前 CPU）：%w", "Core cannot run (possibly incompatible CPU): %w"), err)
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	if line == "" {
		return "", false, errors.New(i18n.T("内核没有返回版本信息", "Core did not print a version"))
	}
	return parseVersionLine(line), IsSmartVersion(line), nil
}

var verTokenRe = regexp.MustCompile(`(?i)\b(v\d+\.\d+\.\d+(?:-[\w.]+)?|alpha-[\w-]+)\b`)

func parseVersionLine(line string) string {
	if m := verTokenRe.FindString(line); m != "" {
		return m
	}
	return line
}

// ListReleases fetches available releases for source ("official" or "smart")
// matching runtime.GOOS/runtime.GOARCH. It uses the GitHub REST API first and
// falls back to GitHub HTML release pages on HTTP 403/429 rate limits.
func ListReleases(ctx context.Context, client *http.Client, source string) ([]Release, error) {
	return listReleasesFor(ctx, client, source, runtime.GOOS, runtime.GOARCH)
}

func listReleasesFor(ctx context.Context, client *http.Client, source, goos, goarch string) ([]Release, error) {
	repo, err := RepoFor(source)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = http.DefaultClient
	}
	rels, apiErr := listReleasesAPI(ctx, client, repo, source, goos, goarch)
	if apiErr == nil && len(rels) > 0 {
		return rels, nil
	}
	// Shared proxy IPs frequently hit GitHub's 60 req/h unauthenticated API limit;
	// fall back to the public releases HTML pages and expanded_assets fragments.
	htmlRels, htmlErr := listReleasesHTML(ctx, client, repo, source, goos, goarch)
	if htmlErr == nil && len(htmlRels) > 0 {
		return htmlRels, nil
	}
	if apiErr != nil {
		return nil, fmt.Errorf(i18n.T("获取版本列表失败：%v", "Failed to fetch releases: %v"), apiErr)
	}
	if htmlErr != nil {
		return nil, fmt.Errorf(i18n.T("获取版本列表失败：%v", "Failed to fetch releases: %v"), htmlErr)
	}
	return nil, errors.New(i18n.T("未找到适用于当前平台的内核版本", "No compatible core releases found"))
}

func listReleasesAPI(ctx context.Context, client *http.Client, repo, source, goos, goarch string) ([]Release, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=20", repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "bowel-coremgr")
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API HTTP %d", resp.StatusCode)
	}
	var raw []struct {
		TagName     string    `json:"tag_name"`
		Name        string    `json:"name"`
		Prerelease  bool      `json:"prerelease"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	var out []Release
	for _, r := range raw {
		if r.TagName == "" || strings.EqualFold(r.TagName, "LightGBM-Model") {
			continue
		}
		var assets []Asset
		for _, a := range r.Assets {
			if assetMatchesPlatform(a.Name, goos, goarch) {
				v, g := parseAssetMeta(a.Name, goos, goarch)
				assets = append(assets, Asset{Name: a.Name, URL: a.BrowserDownloadURL, Size: a.Size, Variant: v, GoVer: g})
			}
		}
		if len(assets) == 0 {
			continue
		}
		name := r.Name
		if name == "" {
			name = r.TagName
		}
		out = append(out, Release{
			Source:      source,
			Tag:         r.TagName,
			Name:        name,
			PublishedAt: r.PublishedAt,
			Prerelease:  r.Prerelease,
			Assets:      assets,
		})
	}
	return out, nil
}

func listReleasesHTML(ctx context.Context, client *http.Client, repo, source, goos, goarch string) ([]Release, error) {
	body, err := fetchText(ctx, client, fmt.Sprintf("https://github.com/%s/releases", repo))
	if err != nil {
		return nil, err
	}
	tags := parseReleaseTagsHTML(body, repo)
	if len(tags) > 12 {
		tags = tags[:12]
	}
	var out []Release
	for _, tag := range tags {
		if strings.EqualFold(tag, "LightGBM-Model") {
			continue
		}
		frag, err := fetchText(ctx, client, fmt.Sprintf("https://github.com/%s/releases/expanded_assets/%s", repo, tag))
		if err != nil {
			continue
		}
		assets := parseExpandedAssetsHTML(frag, repo, goos, goarch)
		if len(assets) == 0 {
			continue
		}
		pre := strings.Contains(strings.ToLower(tag), "alpha") || strings.Contains(strings.ToLower(tag), "pre")
		out = append(out, Release{
			Source:     source,
			Tag:        tag,
			Name:       tag,
			Prerelease: pre,
			Assets:     assets,
		})
	}
	return out, nil
}

func fetchText(ctx context.Context, client *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 bowel-coremgr")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func parseReleaseTagsHTML(html, repo string) []string {
	re := regexp.MustCompile(`href="/` + regexp.QuoteMeta(repo) + `/releases/tag/([^"?#]+)"`)
	seen := map[string]bool{}
	var out []string
	for _, m := range re.FindAllStringSubmatch(html, -1) {
		tag := m[1]
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out
}

func parseExpandedAssetsHTML(html, repo, goos, goarch string) []Asset {
	re := regexp.MustCompile(`href="(/` + regexp.QuoteMeta(repo) + `/releases/download/[^"]+)"`)
	seen := map[string]bool{}
	var out []Asset
	for _, m := range re.FindAllStringSubmatch(html, -1) {
		relURL := m[1]
		if seen[relURL] {
			continue
		}
		seen[relURL] = true
		idx := strings.LastIndex(relURL, "/")
		if idx < 0 {
			continue
		}
		name := relURL[idx+1:]
		if !assetMatchesPlatform(name, goos, goarch) {
			continue
		}
		v, g := parseAssetMeta(name, goos, goarch)
		out = append(out, Asset{
			Name:    name,
			URL:     "https://github.com" + relURL,
			Variant: v,
			GoVer:   g,
		})
	}
	return out
}

func assetMatchesPlatform(name, goos, goarch string) bool {
	low := strings.ToLower(name)
	prefix := fmt.Sprintf("mihomo-%s-%s-", goos, goarch)
	if !strings.HasPrefix(low, prefix) {
		return false
	}
	if goos == "windows" {
		return strings.HasSuffix(low, ".zip")
	}
	return strings.HasSuffix(low, ".gz")
}

var goVerRe = regexp.MustCompile(`^go\d+`)

// parseAssetMeta extracts CPU variant ("v1", "v2", "v3", "compatible", "") and
// optional go toolchain tag ("go120".."go125") from a mihomo archive name.
func parseAssetMeta(name, goos, goarch string) (variant, goVer string) {
	prefix := fmt.Sprintf("mihomo-%s-%s-", goos, goarch)
	rest := strings.TrimPrefix(strings.ToLower(name), prefix)
	rest = strings.TrimSuffix(rest, ".zip")
	rest = strings.TrimSuffix(rest, ".gz")
	parts := strings.Split(rest, "-")
	for _, p := range parts {
		if variant == "" && slices.Contains(Variants, p) {
			variant = p
			continue
		}
		if goVer == "" && goVerRe.MatchString(p) {
			goVer = p
			continue
		}
		if strings.HasPrefix(p, "v") && len(p) > 2 && strings.Contains(p, ".") {
			break
		}
		if p == "alpha" || p == "smart" {
			break
		}
	}
	return variant, goVer
}

// PickAsset chooses the best matching archive for variant, preferring standard
// builds (no legacy go120..go125 suffix).
func PickAsset(assets []Asset, variant string) (Asset, bool) {
	if len(assets) == 0 {
		return Asset{}, false
	}
	want := strings.ToLower(strings.TrimSpace(variant))
	if want == "" {
		want = "v1"
	}
	score := func(a Asset) int {
		s := 0
		if a.Variant == want {
			s += 100
		} else if a.Variant == "v1" {
			s += 50
		} else if a.Variant == "compatible" {
			s += 40
		} else if a.Variant == "" {
			s += 30
		}
		if a.GoVer == "" {
			s += 20
		}
		return s
	}
	best := assets[0]
	bestScore := score(best)
	for _, a := range assets[1:] {
		if sc := score(a); sc > bestScore {
			best = a
			bestScore = sc
		}
	}
	return best, true
}

func makeID(source, tag, variant, assetName string) string {
	safe := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		var b strings.Builder
		for _, r := range s {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
				b.WriteRune(r)
			} else {
				b.WriteByte('-')
			}
		}
		return strings.Trim(b.String(), "-")
	}
	v := variant
	if v == "" {
		v = "default"
	}
	ver := tag
	if m := regexp.MustCompile(`(?i)alpha-smart-[0-9a-f]+`).FindString(assetName); m != "" {
		ver = m
	}
	return safe(source) + "-" + safe(ver) + "-" + safe(v)
}

// Install downloads rel's asset matching variant, extracts the executable,
// verifies it runs via `-v`, and installs it atomically into s.dir.
func (s *Store) Install(ctx context.Context, client *http.Client, rel Release, variant string, progress func(done, total int64)) (Installed, error) {
	asset, ok := PickAsset(rel.Assets, variant)
	if !ok {
		return Installed{}, errors.New(i18n.T("没有找到适配当前系统的下载包", "No asset found for this platform"))
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return Installed{}, err
	}
	tmpDir, err := os.MkdirTemp(s.dir, ".dl-*")
	if err != nil {
		return Installed{}, err
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, filepath.Base(asset.Name))
	if err := downloadFile(ctx, client, asset.URL, archivePath, asset.Size, progress); err != nil {
		return Installed{}, err
	}

	binName := coreBinName()
	extractedPath := filepath.Join(tmpDir, binName)
	if strings.HasSuffix(strings.ToLower(archivePath), ".zip") {
		if err := extractZipExe(archivePath, extractedPath); err != nil {
			return Installed{}, err
		}
	} else if strings.HasSuffix(strings.ToLower(archivePath), ".gz") {
		if err := extractGzip(archivePath, extractedPath); err != nil {
			return Installed{}, err
		}
	} else {
		return Installed{}, fmt.Errorf(i18n.T("不支持的压缩格式: %s", "Unsupported archive format: %s"), asset.Name)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(extractedPath, 0o755)
	}

	ver, isSmart, err := InspectBinary(ctx, extractedPath)
	if err != nil {
		return Installed{}, err
	}
	sum, size, err := fileDigest(extractedPath)
	if err != nil {
		return Installed{}, err
	}

	id := makeID(rel.Source, rel.Tag, asset.Variant, asset.Name)
	if !validID(id) {
		return Installed{}, fmt.Errorf(i18n.T("生成的版本 ID 无效: %s", "Invalid generated ID: %s"), id)
	}
	destDir := filepath.Join(s.dir, id)
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return Installed{}, err
	}
	destBin := filepath.Join(destDir, binName)
	if err := copyAtomic(extractedPath, destBin); err != nil {
		return Installed{}, err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(destBin, 0o755)
	}
	meta := Installed{
		ID:          id,
		Source:      rel.Source,
		Tag:         rel.Tag,
		Version:     ver,
		Variant:     asset.Variant,
		Asset:       asset.Name,
		Path:        destBin,
		Size:        size,
		SHA256:      sum,
		IsSmart:     isSmart,
		InstalledAt: time.Now(),
	}
	b, _ := json.MarshalIndent(meta, "", "  ")
	if err := writeAtomic(filepath.Join(destDir, MetaFileName), b); err != nil {
		return Installed{}, err
	}
	return meta, nil
}

// DownloadModel downloads a catalog LightGBM model to <dataDir>/cores/models/.
func (s *Store) DownloadModel(ctx context.Context, client *http.Client, kind string, progress func(done, total int64)) (string, error) {
	m, ok := ModelByKind(kind)
	if !ok {
		return "", fmt.Errorf(i18n.T("未知的 Smart 模型类型: %s", "Unknown Smart model kind: %s"), kind)
	}
	if err := os.MkdirAll(s.modelsDir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(s.modelsDir, m.FileName)
	if err := downloadFile(ctx, client, m.URL, dst, 0, progress); err != nil {
		return "", err
	}
	return dst, nil
}

// SyncModel mounts the selected model at <coreDir>/Model.bin (or removes it
// when kind is "" or "none").
func (s *Store) SyncModel(coreDir, kind, customPath string) error {
	dst := filepath.Join(coreDir, ModelFileName)
	switch kind {
	case "", ModelNone:
		if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	case ModelCustom:
		src := strings.TrimSpace(customPath)
		if src == "" {
			return errors.New(i18n.T("请先填写自定义 Model.bin 路径", "Please enter a custom Model.bin path"))
		}
		fi, err := os.Stat(src)
		if err != nil || fi.IsDir() {
			return errors.New(i18n.T("找不到自定义 Model.bin 文件", "Custom Model.bin file not found"))
		}
		return copyAtomic(src, dst)
	default:
		src := s.ModelCachePath(kind)
		if src == "" {
			return fmt.Errorf(i18n.T("未知的 Smart 模型类型: %s", "Unknown Smart model kind: %s"), kind)
		}
		if _, err := os.Stat(src); err != nil {
			return errors.New(i18n.T("模型文件尚未下载，请先点击下载", "Model file is not downloaded yet"))
		}
		return copyAtomic(src, dst)
	}
}

// ModelStatus inspects the model mounted in coreDir and its cache status.
func (s *Store) ModelStatus(coreDir, kind, customPath string) ModelStatus {
	st := ModelStatus{Kind: kind, Path: filepath.Join(coreDir, ModelFileName)}
	if fi, err := os.Stat(st.Path); err == nil && !fi.IsDir() && fi.Size() > 0 {
		st.Ready = true
		st.Size = fi.Size()
	}
	if kind == ModelCustom {
		if fi, err := os.Stat(customPath); err == nil && !fi.IsDir() && fi.Size() > 0 {
			st.Cached = true
		}
	} else if p := s.ModelCachePath(kind); p != "" {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			st.Cached = true
		}
	}
	return st
}

// DownloadFullGeoIP downloads a full GeoIP.dat to <coreDir>/GeoIP.dat and
// verifies it with geodata.Lists.
func DownloadFullGeoIP(ctx context.Context, client *http.Client, coreDir, geoURL string) (int, error) {
	if strings.TrimSpace(geoURL) == "" {
		geoURL = FullGeoIPURL
	}
	if err := os.MkdirAll(coreDir, 0o700); err != nil {
		return 0, err
	}
	tmp := filepath.Join(coreDir, geodata.IPFile+".dl.tmp")
	defer os.Remove(tmp)
	if err := downloadFile(ctx, client, geoURL, tmp, 0, nil); err != nil {
		return 0, err
	}
	names, err := geodata.Lists(tmp)
	if err != nil {
		return 0, fmt.Errorf(i18n.T("下载的 GeoIP.dat 格式无效：%w", "Downloaded GeoIP.dat is invalid: %w"), err)
	}
	if len(names) == 0 {
		return 0, errors.New(i18n.T("下载的 GeoIP.dat 内容为空", "Downloaded GeoIP.dat is empty"))
	}
	dst := filepath.Join(coreDir, geodata.IPFile)
	if err := os.Rename(tmp, dst); err != nil {
		if err2 := copyAtomic(tmp, dst); err2 != nil {
			return 0, err2
		}
	}
	return len(names), nil
}

func downloadFile(ctx context.Context, client *http.Client, url, dst string, hintSize int64, progress func(done, total int64)) error {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "bowel-coremgr")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf(i18n.T("下载失败：HTTP %d", "Download failed: HTTP %d"), resp.StatusCode)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = hintSize
	}
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	var done int64
	buf := make([]byte, 64*1024)
	lastPct := -1
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				_ = os.Remove(tmp)
				return werr
			}
			done += int64(n)
			if progress != nil && total > 0 {
				if pct := min(int(done*100/total), 100); pct != lastPct {
					lastPct = pct
					progress(done, total)
				}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			f.Close()
			_ = os.Remove(tmp)
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if progress != nil && total > 0 {
		progress(done, total)
	}
	return os.Rename(tmp, dst)
}

func extractZipExe(zipPath, dst string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ToLower(filepath.Base(f.Name))
		if !strings.HasSuffix(name, ".exe") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeReaderAtomic(dst, rc, 0o700)
		rc.Close()
		return err
	}
	return errors.New(i18n.T("压缩包内未找到可执行文件 (.exe)", "No executable (.exe) found in zip archive"))
}

func extractGzip(gzPath, dst string) error {
	f, err := os.Open(gzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()
	return writeReaderAtomic(dst, gr, 0o755)
}

func fileDigest(path string) (sum string, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func copyAtomic(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	return writeReaderAtomic(dst, f, 0o600)
}

func writeAtomic(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func writeReaderAtomic(dst string, r io.Reader, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
