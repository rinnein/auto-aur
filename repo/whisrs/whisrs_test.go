package whisrs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rinnein/auto-aur/internal/conf"
	"github.com/rinnein/auto-aur/internal/pkgbuild"
	"github.com/rinnein/auto-aur/repo"
)

const (
	vulkanAssetSum = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	vulkanSumsSum  = "1111111111111111111111111111111111111111111111111111111111111111"
	digestSum      = "3333333333333333333333333333333333333333333333333333333333333333"
)

func releaseAssets() []repo.Asset {
	return []repo.Asset{
		{
			Name:   "whisrs-vulkan-bin-0.3.0-1-x86_64.pkg.tar.zst",
			URL:    "https://github.com/rinnein/auto-aur/releases/download/whisrs/whisrs-vulkan-bin-0.3.0-1-x86_64.pkg.tar.zst",
			Size:   20_000_000,
			SHA256: vulkanAssetSum,
		},
		{
			Name: "SHA256SUMS",
			URL:  "https://github.com/rinnein/auto-aur/releases/download/whisrs/SHA256SUMS",
			Size: 110,
		},
	}
}

func sumsBody() string {
	return vulkanSumsSum + "  whisrs-vulkan-bin-0.3.0-1-x86_64.pkg.tar.zst\n"
}

func testUpstream() repo.Upstream {
	return repo.Upstream{
		Tag:     "whisrs",
		Version: "0.3.0",
		Assets:  releaseAssets(),
	}
}

func testNet() repo.Net {
	return repo.Net{
		Checksum: func(string) (string, error) { return sumsBody(), nil },
		Digest:   func(string, string) (string, error) { return digestSum, nil },
	}
}

func TestVersionFromAsset(t *testing.T) {
	cases := []struct {
		name string
		want string
		ok   bool
	}{
		{"whisrs-vulkan-bin-0.3.0-1-x86_64.pkg.tar.zst", "0.3.0", true},
		{"whisrs-vulkan-bin-0.3.1-2-x86_64.pkg.tar.zst", "0.3.1", true},
		{"whisrs-other-bin-0.3.0-1-x86_64.pkg.tar.zst", "", false},
		{"whisrs-vulkan-bin-0.3.0-x86_64.pkg.tar.zst", "", false},
	}
	for _, tc := range cases {
		got, ok := versionFromAsset(tc.name)
		if ok != tc.ok || got != tc.want {
			t.Errorf("versionFromAsset(%q) = (%q, %v) want (%q, %v)", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPkgverFallbackAndValidation(t *testing.T) {
	g := &Generator{}

	up := testUpstream()
	up.Version = ""
	ver, err := g.Pkgver(up)
	if err != nil {
		t.Fatal(err)
	}
	if ver != "0.3.0" {
		t.Fatalf("pkgver=%q want 0.3.0", ver)
	}

	up.Version = "0.3.0-rc1"
	if _, err := g.Pkgver(up); err == nil {
		t.Fatal("hyphen in pkgver must fail")
	}
}

func TestRender(t *testing.T) {
	g := (&Generator{}).WithMaintainer("Rinne <r@example.invalid>", conf.Overrides{})
	gen, err := g.Render(repo.Context{Upstream: testUpstream(), Pkgrel: 2, Net: testNet()})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# Maintainer: Rinne <r@example.invalid>",
		"pkgname=whisrs-vulkan-bin",
		"pkgver=0.3.0",
		"pkgrel=2",
		"license=('MIT')",
		"depends=('gcc-libs' 'alsa-lib' 'libxkbcommon' 'vulkan-icd-loader' 'vulkan-driver')",
		"provides=('whisrs')",
		"conflicts=('whisrs' 'whisrs-git')",
		"options=('!strip' '!debug')",
		`_archive="whisrs-vulkan-bin-0.3.0-1-x86_64.pkg.tar.zst"`,
		`noextract=("${_archive}")`,
		"sha256sums_x86_64=('" + vulkanSumsSum + "')",
		`bsdtar -xf "${srcdir}/${_archive}" -C "${pkgdir}"`,
	} {
		if !strings.Contains(gen.PKGBUILD, want) {
			t.Errorf("missing %q in PKGBUILD:\n%s", want, gen.PKGBUILD)
		}
	}

	p := filepath.Join(t.TempDir(), "PKGBUILD")
	if err := os.WriteFile(p, []byte(gen.PKGBUILD), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("bash", "-n", p).CombinedOutput(); err != nil {
		t.Fatalf("PKGBUILD does not parse: %v\n%s", err, out)
	}
}

func TestSrcinfoViaMakepkg(t *testing.T) {
	required := os.Getenv("AUTO_AUR_REQUIRE_MAKEPKG") != ""
	missing := func(why string) {
		if required {
			t.Fatalf("AUTO_AUR_REQUIRE_MAKEPKG is set but %s", why)
		}
		t.Skip(why)
	}
	if _, err := exec.LookPath("makepkg"); err != nil {
		missing("makepkg is not installed")
	}
	if os.Geteuid() == 0 {
		missing("makepkg refuses to run as root")
	}

	gen, err := (&Generator{}).Render(repo.Context{Upstream: testUpstream(), Pkgrel: 2, Net: testNet()})
	if err != nil {
		t.Fatal(err)
	}
	srcinfo, err := pkgbuild.Srcinfo(gen.PKGBUILD)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"pkgbase = whisrs-vulkan-bin\n",
		"\tpkgver = 0.3.0\n",
		"\tpkgrel = 2\n",
		"\tdepends = vulkan-icd-loader\n",
		"\tdepends = vulkan-driver\n",
		"\tprovides = whisrs\n",
		"\tconflicts = whisrs\n",
		"\tconflicts = whisrs-git\n",
		"\tnoextract = whisrs-vulkan-bin-0.3.0-1-x86_64.pkg.tar.zst\n",
		"\toptions = !strip\n",
		"\toptions = !debug\n",
		"\tsha256sums_x86_64 = " + vulkanSumsSum + "\n",
		"\npkgname = whisrs-vulkan-bin\n",
	} {
		if !strings.Contains(srcinfo, want) {
			t.Errorf("missing %q in .SRCINFO:\n%s", want, srcinfo)
		}
	}
}

func TestChecksumFallbacks(t *testing.T) {
	g := &Generator{}

	net := testNet()
	net.Checksum = func(string) (string, error) { return "", os.ErrDeadlineExceeded }
	gen, err := g.Render(repo.Context{Upstream: testUpstream(), Net: net})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gen.PKGBUILD, vulkanAssetSum) {
		t.Fatalf("expected recorded digest fallback:\n%s", gen.PKGBUILD)
	}

	up := testUpstream()
	kept := up.Assets[:0]
	for _, a := range up.Assets {
		if a.Name == "SHA256SUMS" {
			continue
		}
		a.SHA256 = ""
		kept = append(kept, a)
	}
	up.Assets = kept

	gen, err = g.Render(repo.Context{Upstream: up, Net: testNet()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gen.PKGBUILD, digestSum) {
		t.Fatalf("expected streamed digest fallback:\n%s", gen.PKGBUILD)
	}
}

func TestMissingAssetFails(t *testing.T) {
	up := repo.Upstream{Tag: "whisrs", Version: "0.3.0", Assets: []repo.Asset{{Name: "SHA256SUMS", URL: "u"}}}
	if _, err := (&Generator{}).Render(repo.Context{Upstream: up, Net: testNet()}); err == nil {
		t.Fatal("expected error when package asset is missing")
	}
}

func TestTriggerSelectsWhisrsTask(t *testing.T) {
	tr := repo.Trigger{
		Source: "rinnein/auto-aur",
		Tasks:  []string{"whisrs-*"},
		Tag:    "whisrs",
	}
	selected, unknown := tr.Select()
	if len(unknown) != 0 {
		t.Fatalf("unexpected unknown tasks: %v", unknown)
	}
	if len(selected) != 1 || selected[0] != pkgName {
		t.Fatalf("selected=%v want [%s]", selected, pkgName)
	}

	other := repo.Trigger{
		Source: "rinnein/auto-aur",
		Tasks:  []string{"whisrs-*"},
		Tag:    "unrelated",
	}
	if sel, _ := other.Select(); len(sel) != 0 {
		t.Fatalf("unrelated tag should select nothing, got %v", sel)
	}
}
