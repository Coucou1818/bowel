package coremgr

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestParseReleaseTagsAndAssetsHTML(t *testing.T) {
	tagsHTML := `
		<a href="/vernesong/mihomo/releases/tag/Prerelease-Alpha">Alpha</a>
		<a href="/vernesong/mihomo/releases/tag/Prerelease-Alpha">Alpha</a>
		<a href="/vernesong/mihomo/releases/tag/LightGBM-Model">Model</a>
		<a href="/vernesong/mihomo/releases/tag/v1.19.35">v1.19.35</a>
	`
	tags := parseReleaseTagsHTML(tagsHTML, RepoSmart)
	if len(tags) != 3 || tags[0] != "Prerelease-Alpha" || tags[1] != "LightGBM-Model" {
		t.Fatalf("tags = %v", tags)
	}

	assetsHTML := `
		<a href="/vernesong/mihomo/releases/download/Prerelease-Alpha/mihomo-windows-amd64-v1-go120-alpha-smart-1348c4d.zip">a</a>
		<a href="/vernesong/mihomo/releases/download/Prerelease-Alpha/mihomo-windows-amd64-v1-alpha-smart-1348c4d.zip">b</a>
		<a href="/vernesong/mihomo/releases/download/Prerelease-Alpha/mihomo-windows-amd64-v3-alpha-smart-1348c4d.zip">c</a>
		<a href="/vernesong/mihomo/releases/download/Prerelease-Alpha/mihomo-linux-amd64-v1-alpha-smart-1348c4d.gz">d</a>
	`
	assets := parseExpandedAssetsHTML(assetsHTML, RepoSmart, "windows", "amd64")
	if len(assets) != 3 {
		t.Fatalf("assets len = %d: %+v", len(assets), assets)
	}
	picked, ok := PickAsset(assets, "v1")
	if !ok || picked.Name != "mihomo-windows-amd64-v1-alpha-smart-1348c4d.zip" {
		t.Fatalf("picked v1 = %+v, ok=%v", picked, ok)
	}
	pickedV3, ok := PickAsset(assets, "v3")
	if !ok || pickedV3.Name != "mihomo-windows-amd64-v3-alpha-smart-1348c4d.zip" {
		t.Fatalf("picked v3 = %+v, ok=%v", pickedV3, ok)
	}
}

func TestPickAssetOfficial(t *testing.T) {
	assets := []Asset{
		{Name: "mihomo-windows-amd64-v1-go121-v1.19.34.zip", Variant: "v1", GoVer: "go121"},
		{Name: "mihomo-windows-amd64-v1-v1.19.34.zip", Variant: "v1"},
		{Name: "mihomo-windows-amd64-compatible-v1.19.34.zip", Variant: "compatible"},
		{Name: "mihomo-windows-amd64-v3-v1.19.34.zip", Variant: "v3"},
	}
	got, ok := PickAsset(assets, "v1")
	if !ok || got.Name != "mihomo-windows-amd64-v1-v1.19.34.zip" {
		t.Fatalf("got = %+v", got)
	}
	got, ok = PickAsset(assets, "compatible")
	if !ok || got.Name != "mihomo-windows-amd64-compatible-v1.19.34.zip" {
		t.Fatalf("got = %+v", got)
	}
}

func TestIsSmartVersionAndParseLine(t *testing.T) {
	line := "Mihomo Meta alpha-smart-1348c4d windows amd64 with go1.20.14"
	if !IsSmartVersion(line) {
		t.Fatal("expected smart version")
	}
	if v := parseVersionLine(line); v != "alpha-smart-1348c4d" {
		t.Fatalf("version = %q", v)
	}
	line2 := "Mihomo Meta v1.19.34 windows amd64 with go1.26.11"
	if IsSmartVersion(line2) {
		t.Fatal("did not expect smart version")
	}
	if v := parseVersionLine(line2); v != "v1.19.34" {
		t.Fatalf("version = %q", v)
	}
}

func TestExtractZipExeAndSyncModel(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "test.zip")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("nested/mihomo-windows-amd64.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("fake-exe")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "mihomo.exe")
	if err := extractZipExe(zp, dst); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst)
	if err != nil || string(b) != "fake-exe" {
		t.Fatalf("extracted = %q, err = %v", b, err)
	}

	st := New(dir)
	coreDir := filepath.Join(dir, "core")
	_ = os.MkdirAll(coreDir, 0o700)
	custom := filepath.Join(dir, "my-model.bin")
	_ = os.WriteFile(custom, []byte("model-bytes"), 0o600)
	if err := st.SyncModel(coreDir, ModelCustom, custom); err != nil {
		t.Fatal(err)
	}
	ms := st.ModelStatus(coreDir, ModelCustom, custom)
	if !ms.Ready || ms.Size != int64(len("model-bytes")) {
		t.Fatalf("status = %+v", ms)
	}
	if err := st.SyncModel(coreDir, ModelNone, ""); err != nil {
		t.Fatal(err)
	}
	if st.ModelStatus(coreDir, ModelNone, "").Ready {
		t.Fatal("expected model removed")
	}
}
