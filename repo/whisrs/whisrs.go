package whisrs

import (
	"fmt"
	"strings"

	"github.com/rinnein/auto-aur/internal/conf"
	"github.com/rinnein/auto-aur/internal/pkgbuild"
	"github.com/rinnein/auto-aur/repo"
)

const (
	releaseRepo = "rinnein/auto-aur"
	releaseTag  = "whisrs"

	pkgName     = "whisrs-vulkan-bin"
	virtualName = "whisrs"
	pkgURL      = "https://github.com/y0sif/whisrs"
	licenseName = "MIT"
	pkgDesc     = "Linux-first voice-to-text dictation tool, written in Rust (Vulkan, prebuilt binary)"
)

var (
	depends    = []string{"gcc-libs", "alsa-lib", "libxkbcommon", "vulkan-icd-loader", "vulkan-driver"}
	conflicts  = []string{"whisrs", "whisrs-git"}
	binOptions = []string{"!strip", "!debug"}
)

func init() {
	repo.Register(pkgName, &Generator{})
}

type Generator struct {
	maintainer string
}

func (g *Generator) Pkgname() string { return pkgName }

func (g *Generator) Wanted() repo.Wanted {
	return repo.Wanted{Repo: releaseRepo, Tag: releaseTag}
}

func (g *Generator) WithMaintainer(m string, _ conf.Overrides) repo.Generator {
	cp := *g
	cp.maintainer = m
	return &cp
}

func releaseAsset(up repo.Upstream) (repo.Asset, error) {
	const prefix = pkgName + "-"
	const suffix = "-x86_64.pkg.tar.zst"
	for _, a := range up.Assets {
		if strings.HasPrefix(a.Name, prefix) && strings.HasSuffix(a.Name, suffix) {
			return a, nil
		}
	}
	return repo.Asset{}, fmt.Errorf("%s: release %s has no x86_64 .pkg.tar.zst asset", pkgName, up.Tag)
}

func sumsAsset(up repo.Upstream) (repo.Asset, bool) {
	for _, a := range up.Assets {
		if a.Name == "SHA256SUMS" {
			return a, true
		}
	}
	return repo.Asset{}, false
}

func (g *Generator) Pkgver(up repo.Upstream) (string, error) {
	ver := up.Version
	if ver == "" {
		asset, err := releaseAsset(up)
		if err != nil {
			return "", err
		}
		v, ok := versionFromAsset(asset.Name)
		if !ok {
			return "", fmt.Errorf("%s: cannot determine a version for release %s", pkgName, up.Tag)
		}
		ver = v
	}
	if err := checkPkgver(ver); err != nil {
		return "", err
	}
	return ver, nil
}

func checkPkgver(ver string) error {
	if ver == "" {
		return fmt.Errorf("%s: empty pkgver", pkgName)
	}
	if strings.ContainsAny(ver, " \t\n/:-") {
		return fmt.Errorf("%s: upstream version %q cannot be a pkgver (contains a forbidden character)", pkgName, ver)
	}
	for _, r := range ver {
		if r > 127 {
			return fmt.Errorf("%s: upstream version %q is not ASCII", pkgName, ver)
		}
	}
	return nil
}

// versionFromAsset parses whisrs-vulkan-bin-<ver>-<rel>-x86_64.pkg.tar.zst.
func versionFromAsset(name string) (string, bool) {
	const prefix = pkgName + "-"
	const suffix = "-x86_64.pkg.tar.zst"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return "", false
	}
	verRel := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
	i := strings.LastIndex(verRel, "-")
	if i <= 0 {
		return "", false
	}
	return verRel[:i], true
}

func sumFromSums(sums, name string) string {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		file := strings.TrimPrefix(fields[1], "*")
		if file == name {
			return fields[0]
		}
	}
	return ""
}

func checksum(ctx repo.Context, asset repo.Asset) (string, error) {
	if sums, ok := sumsAsset(ctx.Upstream); ok && ctx.Net.Checksum != nil {
		if body, err := ctx.Net.Checksum(sums.URL); err == nil {
			if sum := sumFromSums(body, asset.Name); sum != "" {
				return sum, nil
			}
		}
	}
	if asset.SHA256 != "" {
		return asset.SHA256, nil
	}
	if ctx.Net.Digest != nil {
		sum, err := ctx.Net.Digest(asset.URL, "sha256")
		if err != nil {
			return "", fmt.Errorf("%s: checksum %s: %w", pkgName, asset.Name, err)
		}
		return sum, nil
	}
	return "", fmt.Errorf("%s: no checksum available for %s", pkgName, asset.Name)
}

func quoteAll(in []string) string {
	parts := make([]string, len(in))
	for i, p := range in {
		parts[i] = "'" + p + "'"
	}
	return strings.Join(parts, " ")
}

func (g *Generator) Render(ctx repo.Context) (repo.Generated, error) {
	asset, err := releaseAsset(ctx.Upstream)
	if err != nil {
		return repo.Generated{}, err
	}
	ver, err := g.Pkgver(ctx.Upstream)
	if err != nil {
		return repo.Generated{}, err
	}
	sum, err := checksum(ctx, asset)
	if err != nil {
		return repo.Generated{}, err
	}
	if len(sum) != 64 || strings.Trim(sum, "0123456789abcdef") != "" {
		return repo.Generated{}, fmt.Errorf("%s: unexpected sha256 %q for %s", pkgName, sum, asset.Name)
	}

	pkgrel := ctx.Pkgrel
	if pkgrel == 0 {
		pkgrel = 1
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Maintainer: %s\n\n", g.maintainer)
	fmt.Fprintf(&b, "pkgname=%s\n", pkgName)
	fmt.Fprintf(&b, "pkgver=%s\n", ver)
	fmt.Fprintf(&b, "pkgrel=%d\n", pkgrel)
	fmt.Fprintf(&b, "pkgdesc=\"%s\"\n", pkgDesc)
	b.WriteString("arch=('x86_64')\n")
	fmt.Fprintf(&b, "url=\"%s\"\n", pkgURL)
	fmt.Fprintf(&b, "license=('%s')\n", licenseName)
	fmt.Fprintf(&b, "depends=(%s)\n", quoteAll(depends))
	fmt.Fprintf(&b, "provides=('%s')\n", virtualName)
	fmt.Fprintf(&b, "conflicts=(%s)\n", quoteAll(conflicts))
	fmt.Fprintf(&b, "options=(%s)\n\n", quoteAll(binOptions))
	fmt.Fprintf(&b, "_archive=\"%s\"\n", asset.Name)
	fmt.Fprintf(&b, "source_x86_64=(\"${_archive}::%s\")\n", asset.URL)
	b.WriteString("noextract=(\"${_archive}\")\n")
	fmt.Fprintf(&b, "sha256sums_x86_64=('%s')\n", sum)
	b.WriteString(`
package() {
  bsdtar -xf "${srcdir}/${_archive}" -C "${pkgdir}" \
    --exclude .PKGINFO --exclude .BUILDINFO --exclude .MTREE --exclude .INSTALL --exclude .CHANGELOG
}
`)

	src := b.String()
	return repo.Generated{
		Pkgname:     pkgName,
		Pkgver:      ver,
		Pkgrel:      pkgrel,
		PKGBUILD:    src,
		Fields:      pkgbuild.Parse(src),
		Fingerprint: ctx.Upstream.Fingerprint,
	}, nil
}
