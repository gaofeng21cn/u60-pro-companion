package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

var (
	htmlUlTagRe            = regexp.MustCompile(`</?ul\b[^>]*>`)
	menuTerminatorRe       = regexp.MustCompile(`(\]\s*;?\s*\}\s*\)\s*;?\s*)$`)
	enhancedMenuRoutes     = `{hash:"#u60_enhanced",path:"auth/u60-enhanced",requireLogin:!0,checkSIMStatus:!1},{hash:"#u60_enhanced_network",path:"auth/u60-enhanced",requireLogin:!0,checkSIMStatus:!1},{hash:"#u60_enhanced_clash",path:"auth/u60-enhanced",requireLogin:!0,checkSIMStatus:!1},{hash:"#u60_enhanced_tailscale",path:"auth/u60-enhanced",requireLogin:!0,checkSIMStatus:!1},{hash:"#u60_enhanced_device",path:"auth/u60-enhanced",requireLogin:!0,checkSIMStatus:!1},{hash:"#u60_enhanced_more",path:"auth/u60-enhanced",requireLogin:!0,checkSIMStatus:!1},{hash:"#u60_enhanced_esim",path:"auth/u60-enhanced",requireLogin:!0,checkSIMStatus:!1}`
	homeDualSimOld         = `"sim ready"!=w.sim_states){var b=t.getPinData();r.page(function(e){var t=e.sim_states;return"sim undetected"==t?r.pageState.NO_SIM:"wait pin"==t?r.pageState.WAIT_PIN:"wait puk"!=t&&0!=e.pinnumber||0==e.puknumber?0==e.puknumber||"sim destroy"==t?r.pageState.PUK_LOCKED:void location.reload():r.pageState.WAIT_PUK}(b))}`
	homeDualSimNew         = `"sim ready"!=("2"==w.simcard_active_slot_temp?w.sim2_states:w.sim_states)){var b=t.getPinData();r.page(function(e){var a="2"==e.current_sim_slot||"2"==w.simcard_active_slot_temp,t=a?e.sim2_states:e.sim_states,n=a?e.sim2_pinnumber:e.pinnumber,u=a?e.sim2_puknumber:e.puknumber;return"sim ready"==t||""==t?r.pageState.OK:"sim undetected"==t?r.pageState.NO_SIM:"wait pin"==t?r.pageState.WAIT_PIN:"wait puk"!=t&&0!=n||0==u?0==u||"sim destroy"==t?r.pageState.PUK_LOCKED:r.pageState.OK:r.pageState.WAIT_PUK}(b))}`
	companionBins          = []string{"u60-panel", "panel-control", "panel-ubus", "panel-wifi-crypto", "panel-relay", "panel-standby", "panel-web", "panel-web-control", "u60-esim"}
	stockWebAssets         = []string{"index.html", "js/main.js", "js/config/ufi/U60Pro/menu.js"}
	optionalStockWebAssets = []string{"js/auth/home.js"}
	metaAssetFiles     = map[string]bool{
		"update-trust-roots.json": true,
		"factory-web.sha256":      true,
		"factory-web-B31.sha256":  true,
	}
)

type SlotReceipt struct {
	Component           string `json:"component"`
	Version             string `json:"version"`
	SHA256              string `json:"sha256,omitempty"`
	Source              string `json:"source"`
	InstalledAt         int64  `json:"installed_at"`
	ReleaseTag          string `json:"release_tag,omitempty"`
	SourceCommit        string `json:"source_commit,omitempty"`
	SourceTree          string `json:"source_tree,omitempty"`
	PublicArchiveSHA256 string `json:"public_archive_sha256,omitempty"`
}

type InstalledVersionsMeta struct {
	Companion       string `json:"companion"`
	ReleaseTag      string `json:"release_tag"`
	Mihomo          string `json:"mihomo"`
	MihomoSHA256    string `json:"mihomo_sha256"`
	Tailscale       string `json:"tailscale"`
	TailscaleSHA256 string `json:"tailscale_sha256"`
	Lpac            string `json:"lpac"`
	LpacBinSHA256   string `json:"lpac_bin_sha256"`
	Rules           string `json:"rules"`
	RulesSHA256     string `json:"rules_sha256"`
}

func patchWebAsset(name string, stock []byte, expectedSHA, cacheTag string) ([]byte, error) {
	if sha(stock) != expectedSHA {
		return nil, fmt.Errorf("原厂网页指纹不匹配: %s", name)
	}
	if cacheTag == "" {
		cacheTag = "20261211-dualsim-1"
	}
	cleanTag := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, cacheTag)
	content := string(stock)
	menuHTML := `<li class="navigation-drawer -u60-enhanced"><div class="label"><a href="#" class="parent-link">增强功能</a></div><ul class="sub-navigation sub-hide"><li class="nav"><a href="#u60_enhanced" class="children-link">总览</a></li><li class="nav"><a href="#u60_enhanced_network" class="children-link">网络</a></li><li class="nav"><a href="#u60_enhanced_clash" class="children-link">代理</a></li><li class="nav"><a href="#u60_enhanced_tailscale" class="children-link">组网</a></li><li class="nav"><a href="#u60_enhanced_device" class="children-link">电源</a></li><li class="nav"><a href="#u60_enhanced_more" class="children-link">工具</a></li><li class="nav"><a href="#u60_enhanced_esim" class="children-link">eSIM</a></li></ul></li>`

	switch name {
	case "index.html":
		anchor := `<ul class="main-navigation-list">`
		if strings.Count(content, anchor) != 1 {
			return nil, errors.New("原厂 index.html 导航结构异常")
		}
		start := strings.Index(content, anchor) + len(anchor)
		depth := 1
		end := -1
		for _, loc := range htmlUlTagRe.FindAllStringIndex(content[start:], -1) {
			tag := content[start+loc[0] : start+loc[1]]
			if strings.HasPrefix(tag, "</") {
				depth--
			} else {
				depth++
			}
			if depth == 0 {
				end = start + loc[0]
				break
			}
		}
		if end < 0 {
			return nil, errors.New("原厂 index.html 导航标签未闭合")
		}
		content = content[:end] + menuHTML + content[end:]
		if strings.Count(content, `data-main="js/main"`) != 1 {
			return nil, errors.New("原厂 index.html 缺少主脚本入口")
		}
		content = strings.Replace(content, `data-main="js/main"`, `data-main="js/main.js?u60=`+cleanTag+`"`, 1)
		headCount := strings.Count(content, "</head>")
		if headCount > 1 {
			return nil, errors.New("原厂 index.html 头部标签重复")
		}
		if headCount == 1 {
			iconCSS := "<style id=\"u60-enhanced-navigation-style\">\n" +
				".navigation-drawer.-u60-enhanced > .label::before{background:center/contain no-repeat url(\"data:image/svg+xml,%3Csvg xmlns=%27http://www.w3.org/2000/svg%27 viewBox=%270 0 24 24%27 fill=%27none%27 stroke=%27%236e7882%27 stroke-width=%271.6%27 stroke-linecap=%27round%27 stroke-linejoin=%27round%27%3E%3Crect x=%273%27 y=%274%27 width=%2718%27 height=%2716%27 rx=%272%27/%3E%3Cpath d=%27M3 9h18M8 4v5M16 4v5M7 13h3M14 13h3M7 17h3M14 17h3%27/%3E%3C/svg%3E\")}\n" +
				".navigation-drawer.-u60-enhanced.imgTransform > .label::before{opacity:1;filter:invert(45%) sepia(48%) saturate(7045%) hue-rotate(197deg) brightness(104%) contrast(94%)}\n" +
				"</style>\n"
			content = strings.Replace(content, "</head>", iconCSS+"</head>", 1)
		}
		return []byte(content), nil
	case "js/main.js":
		old := `require.config({paths:`
		if strings.Count(content, old) != 1 {
			return nil, errors.New("原厂 main.js 加载配置异常")
		}
		return []byte(strings.Replace(content, old, `require.config({urlArgs:"u60=`+cleanTag+`",paths:`, 1)), nil
	case "js/config/ufi/U60Pro/menu.js":
		if strings.Count(content, `return[`) != 1 {
			return nil, errors.New("原厂 menu.js 路由表异常")
		}
		loc := menuTerminatorRe.FindStringIndex(content)
		if loc == nil {
			return nil, errors.New("原厂 menu.js 结尾结构异常")
		}
		prefix := content[:loc[0]]
		sep := ","
		if strings.HasSuffix(strings.TrimSpace(prefix), "[") {
			sep = ""
		}
		return []byte(prefix + sep + enhancedMenuRoutes + content[loc[0]:]), nil
	case "js/auth/home.js":
		if strings.Count(content, homeDualSimOld) != 1 {
			return nil, errors.New("原厂 home.js 双卡状态校验结构异常")
		}
		return []byte(strings.Replace(content, homeDualSimOld, homeDualSimNew, 1)), nil
	default:
		return nil, errors.New("不支持的原厂网页补丁目标: " + name)
	}
}

func (a *App) dataBaseDir() string {
	if a.dataRoot != "" {
		return a.dataRoot
	}
	return "/data"
}

func (a *App) runtimeBaseDir() string {
	if a.runtimeRoot != "" {
		return a.runtimeRoot
	}
	return filepath.Join(a.dataBaseDir(), "u60-runtime")
}

func (a *App) tempBaseDir() string {
	if a.tmpRoot != "" {
		return a.tmpRoot
	}
	return "/tmp"
}

func (a *App) isLiveDeviceEnv() bool {
	return (a.dataRoot == "" || a.dataRoot == "/data") && a.testHealthVerify == nil
}

func atomicSymlink(target, linkPath string) error {
	if err := os.MkdirAll(filepath.Dir(linkPath), 0755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.next.%d", linkPath, time.Now().UnixNano())
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, linkPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func slotVersion(familyDir, pointer string) string {
	dest, err := os.Readlink(filepath.Join(familyDir, pointer))
	if err != nil {
		return ""
	}
	return filepath.Base(dest)
}

func readSlotReceipt(slotDir string) SlotReceipt {
	var r SlotReceipt
	b, err := os.ReadFile(filepath.Join(slotDir, "slot-receipt.json"))
	if err == nil && len(b) <= 16384 {
		_ = json.Unmarshal(b, &r)
	}
	return r
}

func writeSlotReceipt(slotDir string, r SlotReceipt) error {
	return atomicWrite(filepath.Join(slotDir, "slot-receipt.json"), mustJSON(r), 0600)
}

func copyFileMode(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	dstDir := filepath.Dir(dst)
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dstDir, ".u60-cp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func linkOrCopyFile(src, dst string, mode os.FileMode) error {
	realSrc, err := filepath.EvalSymlinks(src)
	if err != nil {
		realSrc = src
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.lnk.%d", dst, time.Now().UnixNano())
	_ = os.Remove(tmp)
	if os.Link(realSrc, tmp) == nil {
		if err := os.Chmod(tmp, mode); err == nil {
			if err := os.Rename(tmp, dst); err == nil {
				return nil
			}
		}
		_ = os.Remove(tmp)
	}
	return copyFileMode(realSrc, dst, mode)
}

func copyDirRecursiveFiltered(srcDir, dstDir string, skipRel map[string]bool, useLink bool) error {
	return filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil || rel == "." {
			return err
		}
		if skipRel != nil && (skipRel[rel] || skipRel[filepath.Base(rel)]) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dstDir, rel)
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("不允许复制符号链接: " + rel)
		}
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		if useLink {
			return linkOrCopyFile(path, target, mode)
		}
		return copyFileMode(path, target, mode)
	})
}

func copyDirRecursive(srcDir, dstDir string) error {
	return copyDirRecursiveFiltered(srcDir, dstDir, nil, false)
}

// normalizePublicTreePerms explicitly enforces 0755 on directories and 0644 on
// regular files, bypassing the daemon's umask 077 so OverlayFS lowerdirs and
// external-ui directories remain world-traversable by stock web servers.
func normalizePublicTreePerms(rootDir string) error {
	st, err := os.Lstat(rootDir)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New("静态目录不是合法目录: " + rootDir)
	}
	return filepath.Walk(rootDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("静态目录不允许符号链接: " + path)
		}
		if info.IsDir() {
			return os.Chmod(path, 0755)
		}
		return os.Chmod(path, 0644)
	})
}

func replaceDirAtomic(srcDir, dstDir string) error {
	if err := os.MkdirAll(filepath.Dir(dstDir), 0755); err != nil {
		return err
	}
	stamp := time.Now().UnixNano()
	nextDir := fmt.Sprintf("%s.next.%d", dstDir, stamp)
	oldDir := fmt.Sprintf("%s.old.%d", dstDir, stamp)
	_ = os.RemoveAll(nextDir)
	if err := os.MkdirAll(nextDir, 0755); err != nil {
		return err
	}
	if err := copyDirRecursiveFiltered(srcDir, nextDir, nil, false); err != nil {
		_ = os.RemoveAll(nextDir)
		return err
	}
	hadOld := false
	if _, err := os.Lstat(dstDir); err == nil {
		if err := os.Rename(dstDir, oldDir); err != nil {
			_ = os.RemoveAll(nextDir)
			return err
		}
		hadOld = true
	}
	if err := os.Rename(nextDir, dstDir); err != nil {
		_ = os.RemoveAll(nextDir)
		if hadOld {
			_ = os.Rename(oldDir, dstDir)
		}
		return err
	}
	if hadOld {
		_ = os.RemoveAll(oldDir)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sanitizeSlotVer(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' || r == '+' {
			return r
		}
		return '-'
	}, s)
	if len(clean) > 60 {
		clean = clean[:60]
	}
	if !safeSlotVerRe.MatchString(clean) {
		return "baseline"
	}
	return clean
}

func (a *App) readInstalledVersions() InstalledVersionsMeta {
	var meta InstalledVersionsMeta
	if b, err := os.ReadFile(a.panelPath("installed-versions.json")); err == nil && len(b) <= 16384 {
		_ = json.Unmarshal(b, &meta)
	}
	if meta.Companion == "" {
		if b, err := os.ReadFile(filepath.Join(a.dataBaseDir(), "u60-web", "public", "u60-extension-version.txt")); err == nil {
			tag := strings.TrimSpace(string(b))
			tag = strings.TrimPrefix(tag, "v")
			tag = strings.TrimSuffix(tag, "-companion")
			if safeSlotVerRe.MatchString(tag) && strings.Contains(tag, ".") {
				meta.Companion = tag
			}
		}
	}
	if meta.Companion == "" {
		meta.Companion = sanitizeSlotVer(a.installedRelease())
	}
	return meta
}

func (a *App) currentSlotInfo(id, familyRel string) (string, string, SlotReceipt) {
	fam := filepath.Join(a.runtimeBaseDir(), familyRel)
	cur := slotVersion(fam, "current")
	prev := slotVersion(fam, "previous")
	if cur != "" {
		return cur, prev, readSlotReceipt(filepath.Join(fam, "versions", cur))
	}
	meta := a.readInstalledVersions()
	panelDir := a.panelDir
	if panelDir == "" {
		panelDir = filepath.Join(a.dataBaseDir(), "u60-panel")
	}
	clashDir := a.root
	if clashDir == "" {
		clashDir = filepath.Join(a.dataBaseDir(), "u60-clash")
	}
	switch id {
	case "companion":
		if _, err := os.Stat(filepath.Join(panelDir, "u60-panel")); err == nil {
			v := meta.Companion
			if v == "" {
				v = "baseline"
			}
			return v, "", SlotReceipt{Component: "companion", Version: v, ReleaseTag: meta.ReleaseTag}
		}
	case "lpac":
		if _, err := os.Stat(filepath.Join(panelDir, "lpac")); err == nil {
			v := meta.Lpac
			if v == "" {
				v = "baseline"
			}
			return v, "", SlotReceipt{Component: "lpac", Version: v}
		}
	case "mihomo":
		if _, err := os.Stat(filepath.Join(clashDir, "mihomo")); err == nil {
			v := meta.Mihomo
			if v == "" {
				v = "baseline"
			}
			return v, "", SlotReceipt{Component: "mihomo", Version: v, SHA256: meta.MihomoSHA256}
		}
	case "tailscale":
		if _, err := os.Stat(filepath.Join(a.dataBaseDir(), "tailscale", "bin", "tailscaled")); err == nil {
			v := meta.Tailscale
			if v == "" {
				v = "baseline"
			}
			return v, "", SlotReceipt{Component: "tailscale", Version: v, SHA256: meta.TailscaleSHA256}
		}
	case "rules":
		entries, _ := os.ReadDir(filepath.Join(clashDir, "rules"))
		for _, ent := range entries {
			if strings.HasSuffix(ent.Name(), ".mrs") {
				v := meta.Rules
				if v == "" {
					v = "baseline"
				}
				return v, "", SlotReceipt{Component: "rules", Version: v, SHA256: meta.RulesSHA256}
			}
		}
	}
	return "", "", SlotReceipt{}
}

func (a *App) ensureRuntimeBootstrap() error {
	rt := a.runtimeBaseDir()
	for _, sub := range []string{
		"companion/versions",
		"engines/mihomo/versions",
		"engines/tailscale/versions",
		"engines/lpac/versions",
		"rules/versions",
		"cache",
		"staging",
		"active-leases",
		"state",
	} {
		if err := os.MkdirAll(filepath.Join(rt, sub), 0700); err != nil {
			return err
		}
	}
	panelDir := a.panelDir
	if panelDir == "" {
		panelDir = filepath.Join(a.dataBaseDir(), "u60-panel")
	}
	if st, err := os.Lstat(panelDir); err == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			return errors.New("/data/u60-panel 必须保持真实目录，拒绝软链化")
		}
	} else {
		return nil
	}

	meta := a.readInstalledVersions()
	compFamily := filepath.Join(rt, "companion")
	if slotVersion(compFamily, "current") == "" {
		baseVer := sanitizeSlotVer(meta.Companion)
		if baseVer == "" {
			baseVer = "baseline"
		}
		slotDir := filepath.Join(compFamily, "versions", baseVer)
		for _, sub := range []string{"bin", "scripts", "web-extension", "meta", "clash-ui"} {
			if err := os.MkdirAll(filepath.Join(slotDir, sub), 0755); err != nil {
				return err
			}
		}
		for _, bin := range companionBins {
			src := filepath.Join(panelDir, bin)
			if st, err := os.Lstat(src); err == nil && st.Mode().IsRegular() {
				if err := linkOrCopyFile(src, filepath.Join(slotDir, "bin", bin), 0700); err != nil {
					return err
				}
			}
		}
		entries, _ := os.ReadDir(panelDir)
		for _, ent := range entries {
			if !strings.HasSuffix(ent.Name(), ".sh") || ent.Name() == "portable-boot.sh" {
				continue
			}
			src := filepath.Join(panelDir, ent.Name())
			if st, err := os.Lstat(src); err == nil && st.Mode().IsRegular() {
				if err := linkOrCopyFile(src, filepath.Join(slotDir, "scripts", ent.Name()), 0700); err != nil {
					return err
				}
			}
		}
		clashDir := a.root
		if clashDir == "" {
			clashDir = filepath.Join(a.dataBaseDir(), "u60-clash")
		}
		if st, err := os.Lstat(filepath.Join(clashDir, "ui")); err == nil && st.IsDir() {
			_ = copyDirRecursiveFiltered(filepath.Join(clashDir, "ui"), filepath.Join(slotDir, "clash-ui", "ui"), nil, true)
		}
		if st, err := os.Lstat(filepath.Join(clashDir, "config.example.yaml")); err == nil && st.Mode().IsRegular() {
			_ = linkOrCopyFile(filepath.Join(clashDir, "config.example.yaml"), filepath.Join(slotDir, "clash-ui", "config.example.yaml"), 0600)
		}
		webDir := filepath.Join(a.dataBaseDir(), "u60-web")
		_ = os.Chmod(webDir, 0755)
		webPub := filepath.Join(webDir, "public")
		if st, err := os.Lstat(webPub); err == nil && st.IsDir() {
			_ = normalizePublicTreePerms(webPub)
			_ = copyDirRecursiveFiltered(webPub, filepath.Join(slotDir, "web-public"), metaAssetFiles, true)
			_ = normalizePublicTreePerms(filepath.Join(slotDir, "web-public"))
		}
		for mf := range metaAssetFiles {
			srcM := filepath.Join(webDir, mf)
			if st, err := os.Lstat(srcM); err == nil && st.Mode().IsRegular() {
				_ = linkOrCopyFile(srcM, filepath.Join(slotDir, "meta", mf), 0600)
			}
		}
		_ = writeSlotReceipt(slotDir, SlotReceipt{
			Component:   "companion",
			Version:     baseVer,
			ReleaseTag:  meta.ReleaseTag,
			Source:      "flat-bootstrap",
			InstalledAt: time.Now().Unix(),
		})
		if err := atomicSymlink(filepath.Join("versions", baseVer), filepath.Join(compFamily, "current")); err != nil {
			return err
		}
		for _, bin := range companionBins {
			if _, err := os.Stat(filepath.Join(slotDir, "bin", bin)); err == nil {
				if err := atomicSymlink(filepath.Join(compFamily, "current", "bin", bin), filepath.Join(panelDir, bin)); err != nil {
					return err
				}
			}
		}
		scriptEntries, _ := os.ReadDir(filepath.Join(slotDir, "scripts"))
		for _, ent := range scriptEntries {
			if ent.Name() == "web-mount.sh" || ent.Name() == "portable-boot.sh" {
				continue
			}
			if err := atomicSymlink(filepath.Join(compFamily, "current", "scripts", ent.Name()), filepath.Join(panelDir, ent.Name())); err != nil {
				return err
			}
		}
	}

	lpacFamily := filepath.Join(rt, "engines", "lpac")
	lpacPath := filepath.Join(panelDir, "lpac")
	if slotVersion(lpacFamily, "current") == "" {
		if st, err := os.Lstat(lpacPath); err == nil && st.Mode().IsRegular() {
			ver := sanitizeSlotVer(meta.Lpac)
			if ver == "" {
				ver = "baseline"
			}
			slotDir := filepath.Join(lpacFamily, "versions", ver)
			if err := linkOrCopyFile(lpacPath, filepath.Join(slotDir, "bin", "lpac"), 0700); err == nil {
				_ = writeSlotReceipt(slotDir, SlotReceipt{Component: "lpac", Version: ver, Source: "flat-bootstrap", InstalledAt: time.Now().Unix()})
				_ = atomicSymlink(filepath.Join("versions", ver), filepath.Join(lpacFamily, "current"))
				_ = atomicSymlink(filepath.Join(lpacFamily, "current", "bin", "lpac"), lpacPath)
			}
		}
	}

	clashDir := a.root
	if clashDir == "" {
		clashDir = filepath.Join(a.dataBaseDir(), "u60-clash")
	}
	mhFamily := filepath.Join(rt, "engines", "mihomo")
	mhPath := filepath.Join(clashDir, "mihomo")
	if slotVersion(mhFamily, "current") == "" {
		if st, err := os.Lstat(mhPath); err == nil && st.Mode().IsRegular() {
			ver := sanitizeSlotVer(meta.Mihomo)
			if ver == "" {
				ver = "baseline"
			}
			slotDir := filepath.Join(mhFamily, "versions", ver)
			if err := linkOrCopyFile(mhPath, filepath.Join(slotDir, "bin", "mihomo"), 0700); err == nil {
				sum := meta.MihomoSHA256
				if sum == "" {
					sum, _ = fileSHA256(filepath.Join(slotDir, "bin", "mihomo"))
				}
				_ = writeSlotReceipt(slotDir, SlotReceipt{Component: "mihomo", Version: ver, SHA256: sum, Source: "flat-bootstrap", InstalledAt: time.Now().Unix()})
				_ = atomicSymlink(filepath.Join("versions", ver), filepath.Join(mhFamily, "current"))
				_ = atomicSymlink(filepath.Join(mhFamily, "current", "bin", "mihomo"), mhPath)
			}
		}
	}

	tsDir := filepath.Join(a.dataBaseDir(), "tailscale")
	tsFamily := filepath.Join(rt, "engines", "tailscale")
	tsdPath := filepath.Join(tsDir, "bin", "tailscaled")
	if slotVersion(tsFamily, "current") == "" {
		if st, err := os.Lstat(tsdPath); err == nil && st.Mode().IsRegular() {
			ver := sanitizeSlotVer(meta.Tailscale)
			if ver == "" {
				ver = "baseline"
			}
			slotDir := filepath.Join(tsFamily, "versions", ver)
			copied := false
			for _, bin := range []string{"tailscale", "tailscaled"} {
				src := filepath.Join(tsDir, "bin", bin)
				if st2, err := os.Lstat(src); err == nil && st2.Mode().IsRegular() {
					if linkOrCopyFile(src, filepath.Join(slotDir, "bin", bin), 0700) == nil {
						copied = true
					}
				}
			}
			if copied {
				_ = writeSlotReceipt(slotDir, SlotReceipt{Component: "tailscale", Version: ver, SHA256: meta.TailscaleSHA256, Source: "flat-bootstrap", InstalledAt: time.Now().Unix()})
				_ = atomicSymlink(filepath.Join("versions", ver), filepath.Join(tsFamily, "current"))
				for _, bin := range []string{"tailscale", "tailscaled"} {
					if _, err := os.Stat(filepath.Join(slotDir, "bin", bin)); err == nil {
						_ = atomicSymlink(filepath.Join(tsFamily, "current", "bin", bin), filepath.Join(tsDir, "bin", bin))
					}
				}
			}
		}
	}

	rulesFamily := filepath.Join(rt, "rules")
	rulesDir := filepath.Join(clashDir, "rules")
	if slotVersion(rulesFamily, "current") == "" {
		entries, _ := os.ReadDir(rulesDir)
		seeded := false
		ver := sanitizeSlotVer(meta.Rules)
		if ver == "" {
			ver = "baseline"
		}
		slotDir := filepath.Join(rulesFamily, "versions", ver)
		for _, ent := range entries {
			if !strings.HasSuffix(ent.Name(), ".mrs") {
				continue
			}
			src := filepath.Join(rulesDir, ent.Name())
			if st, err := os.Lstat(src); err == nil && st.Mode().IsRegular() {
				if linkOrCopyFile(src, filepath.Join(slotDir, ent.Name()), 0600) == nil {
					seeded = true
				}
			}
		}
		if seeded {
			_ = writeSlotReceipt(slotDir, SlotReceipt{Component: "rules", Version: ver, SHA256: meta.RulesSHA256, Source: "flat-bootstrap", InstalledAt: time.Now().Unix()})
			_ = atomicSymlink(filepath.Join("versions", ver), filepath.Join(rulesFamily, "current"))
			slotEntries, _ := os.ReadDir(slotDir)
			for _, ent := range slotEntries {
				if strings.HasSuffix(ent.Name(), ".mrs") {
					_ = atomicSymlink(filepath.Join(rulesFamily, "current", ent.Name()), filepath.Join(rulesDir, ent.Name()))
				}
			}
		}
	}
	return nil
}

func extractSafeTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return errors.New("归档 gzip 解压失败")
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var totalBytes int64
	fileCount := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("归档 tar 读取失败")
		}
		fileCount++
		if fileCount > 512 {
			return errors.New("归档条目数超出安全上限")
		}
		clean := filepath.Clean(hdr.Name)
		if clean == "." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") || strings.Contains(clean, `\`) {
			return errors.New("拒绝不安全的归档路径: " + hdr.Name)
		}
		target := filepath.Join(destDir, clean)
		if !strings.HasPrefix(target, filepath.Clean(destDir)+string(os.PathSeparator)) {
			return errors.New("拒绝越界归档路径")
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > 160*1024*1024 || totalBytes+hdr.Size > 220*1024*1024 {
				return errors.New("归档解压体积超出安全上限")
			}
			totalBytes += hdr.Size
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0777
			if mode == 0 {
				mode = 0644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, mode)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, hdr.Size+1))
			closeErr := out.Close()
			if copyErr != nil || closeErr != nil || n != hdr.Size {
				return errors.New("归档文件写入不完整")
			}
		default:
			return errors.New("归档中禁止包含符号链接或特殊设备节点")
		}
	}
	sumsPath := filepath.Join(destDir, "SHA256SUMS")
	if b, err := os.ReadFile(sumsPath); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			parts := strings.SplitN(line, "  ", 2)
			if len(parts) != 2 {
				return errors.New("槽归档 SHA256SUMS 格式无效")
			}
			rel := filepath.Clean(parts[1])
			if strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "..") {
				return errors.New("槽归档 SHA256SUMS 路径不安全")
			}
			got, err := fileSHA256(filepath.Join(destDir, rel))
			if err != nil || got != parts[0] {
				return errors.New("槽归档内部文件校验不一致: " + rel)
			}
		}
	}
	return nil
}

func isKnownStockWebAsset(name string) bool {
	for _, a := range stockWebAssets {
		if a == name {
			return true
		}
	}
	for _, a := range optionalStockWebAssets {
		if a == name {
			return true
		}
	}
	return false
}

func orderedStockAssets(expected map[string]string) []string {
	out := make([]string, 0, len(stockWebAssets)+len(optionalStockWebAssets))
	out = append(out, stockWebAssets...)
	for _, name := range optionalStockWebAssets {
		if _, ok := expected[name]; ok {
			out = append(out, name)
		}
	}
	return out
}

func (a *App) locateStockWebDir(expected map[string]string) (string, error) {
	candidates := []string{}
	if a.stockWebDir != "" {
		candidates = append(candidates, a.stockWebDir)
	}
	candidates = append(candidates, filepath.Join(a.tempBaseDir(), "u60-stock-web"))
	if a.isLiveDeviceEnv() {
		if _, err := os.Lstat("/usr/zte_web/web/u60-extension-version.txt"); err != nil {
			candidates = append(candidates, "/usr/zte_web/web")
		}
	}
	assets := orderedStockAssets(expected)
	for _, dir := range candidates {
		ok := true
		for _, name := range assets {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || sha(b) != expected[name] {
				ok = false
				break
			}
		}
		if ok {
			return dir, nil
		}
	}
	return "", errors.New("未找到指纹匹配的原厂只读网页目录（请先执行 mount.sh start 以建立只读绑定）")
}

func (a *App) loadFactoryWebHashes(variant, stageDir string) (map[string]string, error) {
	fname := "factory-web.sha256"
	if variant == "B31" {
		fname = "factory-web-B31.sha256"
	}
	candidates := []string{
		filepath.Join(stageDir, "meta", fname),
		filepath.Join(stageDir, "web-extension", fname),
		filepath.Join(a.dataBaseDir(), "u60-web", fname),
		filepath.Join(a.dataBaseDir(), "u60-web", "factory.sha256"),
	}
	for _, p := range candidates {
		b, err := os.ReadFile(p)
		if err != nil || len(b) > 8192 {
			continue
		}
		out := map[string]string{}
		valid := true
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			parts := strings.SplitN(strings.TrimSpace(line), "  ", 2)
			if len(parts) != 2 || !hex64Re.MatchString(parts[0]) || !isKnownStockWebAsset(parts[1]) {
				valid = false
				break
			}
			out[parts[1]] = parts[0]
		}
		if !valid {
			continue
		}
		allRequired := true
		for _, req := range stockWebAssets {
			if _, ok := out[req]; !ok {
				allRequired = false
				break
			}
		}
		if allRequired {
			return out, nil
		}
	}
	return nil, errors.New("缺少原厂网页 SHA-256 基线清单")
}

func (a *App) stageCompanionSlot(spec CompanionSpec, archiveFile, variant string) (string, error) {
	rt := a.runtimeBaseDir()
	stageDir := filepath.Join(rt, "staging", fmt.Sprintf("companion-%s-%d", spec.Version, time.Now().UnixNano()))
	if err := os.MkdirAll(stageDir, 0700); err != nil {
		return "", err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()
	if err := extractSafeTarGz(archiveFile, stageDir); err != nil {
		return "", err
	}
	for _, reqBin := range []string{"u60-panel", "panel-control", "panel-web", "panel-web-control"} {
		p := filepath.Join(stageDir, "bin", reqBin)
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			return "", errors.New("伴侣槽归档缺少关键可执行文件: " + reqBin)
		}
		_ = os.Chmod(p, 0700)
	}
	expectedHashes, err := a.loadFactoryWebHashes(variant, stageDir)
	if err != nil {
		return "", err
	}
	stockDir, err := a.locateStockWebDir(expectedHashes)
	if err != nil {
		return "", err
	}
	webPubStage := filepath.Join(stageDir, "web-public")
	if err := os.MkdirAll(webPubStage, 0755); err != nil {
		return "", err
	}
	if st, err := os.Stat(filepath.Join(stageDir, "web-extension")); err == nil && st.IsDir() {
		if err := copyDirRecursiveFiltered(filepath.Join(stageDir, "web-extension"), webPubStage, metaAssetFiles, false); err != nil {
			return "", err
		}
	}
	for _, asset := range orderedStockAssets(expectedHashes) {
		raw, err := os.ReadFile(filepath.Join(stockDir, asset))
		if err != nil {
			return "", err
		}
		patched, err := patchWebAsset(asset, raw, expectedHashes[asset], spec.Version)
		if err != nil {
			return "", err
		}
		target := filepath.Join(webPubStage, asset)
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return "", err
		}
		if err := atomicWrite(target, patched, 0644); err != nil {
			return "", err
		}
	}
	_ = atomicWrite(filepath.Join(webPubStage, "u60-extension-version.txt"), []byte(spec.ReleaseTag+"\n"), 0644)
	if err := normalizePublicTreePerms(webPubStage); err != nil {
		return "", err
	}
	if st, err := os.Lstat(filepath.Join(stageDir, "clash-ui", "ui")); err == nil && st.IsDir() {
		if err := normalizePublicTreePerms(filepath.Join(stageDir, "clash-ui", "ui")); err != nil {
			return "", err
		}
	}
	if err := writeSlotReceipt(stageDir, SlotReceipt{
		Component:           "companion",
		Version:             spec.Version,
		SHA256:              spec.SHA256,
		Source:              "online-channel",
		InstalledAt:         time.Now().Unix(),
		ReleaseTag:          spec.ReleaseTag,
		SourceCommit:        spec.SourceCommit,
		SourceTree:          spec.SourceTree,
		PublicArchiveSHA256: spec.PublicArchiveSHA256,
	}); err != nil {
		return "", err
	}
	finalSlot := filepath.Join(rt, "companion", "versions", spec.Version)
	if err := os.MkdirAll(filepath.Dir(finalSlot), 0700); err != nil {
		return "", err
	}
	_ = os.RemoveAll(finalSlot)
	if err := os.Rename(stageDir, finalSlot); err != nil {
		return "", err
	}
	cleanup = false
	return finalSlot, nil
}

func (a *App) stageEngineSlot(id string, spec EngineSpec, archiveFile string) (string, error) {
	rt := a.runtimeBaseDir()
	stageDir := filepath.Join(rt, "staging", fmt.Sprintf("engine-%s-%s-%d", id, spec.Version, time.Now().UnixNano()))
	binDir := filepath.Join(stageDir, "bin")
	if err := os.MkdirAll(binDir, 0700); err != nil {
		return "", err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()

	switch spec.Format {
	case "raw":
		if len(spec.Binaries) != 1 {
			return "", errors.New("raw 引擎格式仅支持单二进制")
		}
		if err := copyFileMode(archiveFile, filepath.Join(binDir, spec.Binaries[0]), 0700); err != nil {
			return "", err
		}
	case "gzip":
		if len(spec.Binaries) != 1 {
			return "", errors.New("gzip 引擎格式仅支持单二进制")
		}
		f, err := os.Open(archiveFile)
		if err != nil {
			return "", err
		}
		gz, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return "", errors.New("引擎 gzip 解压失败")
		}
		tmpOut, err := os.CreateTemp(binDir, ".u60-eng-*")
		if err != nil {
			gz.Close()
			f.Close()
			return "", err
		}
		tmpName := tmpOut.Name()
		const maxEng = int64(160 * 1024 * 1024)
		written, copyErr := io.Copy(tmpOut, io.LimitReader(gz, maxEng+1))
		gzErr := gz.Close()
		_ = f.Close()
		chmodErr := tmpOut.Chmod(0700)
		syncErr := tmpOut.Sync()
		closeErr := tmpOut.Close()
		if copyErr != nil || gzErr != nil || chmodErr != nil || syncErr != nil || closeErr != nil || written <= 0 || written > maxEng {
			_ = os.Remove(tmpName)
			return "", errors.New("引擎流式解压超限或失败")
		}
		if err := os.Rename(tmpName, filepath.Join(binDir, spec.Binaries[0])); err != nil {
			_ = os.Remove(tmpName)
			return "", err
		}
	case "tar.gz", "tailscale-tgz":
		unpackDir := filepath.Join(stageDir, "unpack")
		if err := os.MkdirAll(unpackDir, 0700); err != nil {
			return "", err
		}
		if err := extractSafeTarGz(archiveFile, unpackDir); err != nil {
			return "", err
		}
		for _, wantBin := range spec.Binaries {
			found := ""
			_ = filepath.Walk(unpackDir, func(path string, info os.FileInfo, err error) error {
				if err == nil && info.Mode().IsRegular() && filepath.Base(path) == wantBin && found == "" {
					found = path
				}
				return nil
			})
			if found == "" {
				return "", fmt.Errorf("引擎归档缺少二进制 %s", wantBin)
			}
			if err := linkOrCopyFile(found, filepath.Join(binDir, wantBin), 0700); err != nil {
				return "", err
			}
		}
		_ = os.RemoveAll(unpackDir)
	default:
		return "", errors.New("不支持的引擎包格式: " + spec.Format)
	}

	if err := writeSlotReceipt(stageDir, SlotReceipt{
		Component:   id,
		Version:     spec.Version,
		SHA256:      spec.SHA256,
		Source:      "online-channel",
		InstalledAt: time.Now().Unix(),
	}); err != nil {
		return "", err
	}
	finalSlot := filepath.Join(rt, "engines", id, "versions", spec.Version)
	if err := os.MkdirAll(filepath.Dir(finalSlot), 0700); err != nil {
		return "", err
	}
	_ = os.RemoveAll(finalSlot)
	if err := os.Rename(stageDir, finalSlot); err != nil {
		return "", err
	}
	cleanup = false
	return finalSlot, nil
}

func (a *App) stageRulesSlot(spec RulesBundleSpec, downloaded map[string]string) (string, string, error) {
	rt := a.runtimeBaseDir()
	stageDir := filepath.Join(rt, "staging", fmt.Sprintf("rules-%s-%d", spec.BundleVersion, time.Now().UnixNano()))
	if err := os.MkdirAll(stageDir, 0700); err != nil {
		return "", "", err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()
	keys := make([]string, 0, len(spec.Items))
	for k := range spec.Items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var digestInput strings.Builder
	for _, k := range keys {
		it := spec.Items[k]
		if err := linkOrCopyFile(downloaded[k], filepath.Join(stageDir, it.FileName), 0600); err != nil {
			return "", "", err
		}
		digestInput.WriteString(k + ":" + it.SHA256 + "\n")
	}
	bundleSHA := sha([]byte(digestInput.String()))
	if err := writeSlotReceipt(stageDir, SlotReceipt{
		Component:   "rules",
		Version:     spec.BundleVersion,
		SHA256:      bundleSHA,
		Source:      "online-channel",
		InstalledAt: time.Now().Unix(),
	}); err != nil {
		return "", "", err
	}
	finalSlot := filepath.Join(rt, "rules", "versions", spec.BundleVersion)
	if err := os.MkdirAll(filepath.Dir(finalSlot), 0700); err != nil {
		return "", "", err
	}
	_ = os.RemoveAll(finalSlot)
	if err := os.Rename(stageDir, finalSlot); err != nil {
		return "", "", err
	}
	cleanup = false
	return finalSlot, bundleSHA, nil
}

func (a *App) activateSlotPointer(familyDir, newVer string) (string, error) {
	oldCur := slotVersion(familyDir, "current")
	if oldCur != "" && oldCur != newVer {
		if err := atomicSymlink(filepath.Join("versions", oldCur), filepath.Join(familyDir, "previous")); err != nil {
			return oldCur, err
		}
	}
	if err := atomicSymlink(filepath.Join("versions", newVer), filepath.Join(familyDir, "current")); err != nil {
		return oldCur, err
	}
	return oldCur, nil
}

func (a *App) syncCompanionMaterializedLinks() error {
	rt := a.runtimeBaseDir()
	compCur := filepath.Join(rt, "companion", "current")
	panelDir := a.panelDir
	if panelDir == "" {
		panelDir = filepath.Join(a.dataBaseDir(), "u60-panel")
	}
	for _, bin := range companionBins {
		if _, err := os.Stat(filepath.Join(compCur, "bin", bin)); err == nil {
			if err := atomicSymlink(filepath.Join(compCur, "bin", bin), filepath.Join(panelDir, bin)); err != nil {
				return err
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(compCur, "scripts")); err == nil {
		for _, ent := range entries {
			if strings.HasSuffix(ent.Name(), ".sh") && ent.Name() != "portable-boot.sh" && ent.Name() != "web-mount.sh" {
				if err := atomicSymlink(filepath.Join(compCur, "scripts", ent.Name()), filepath.Join(panelDir, ent.Name())); err != nil {
					return err
				}
			}
		}
	}

	webDir := filepath.Join(a.dataBaseDir(), "u60-web")
	if err := os.MkdirAll(webDir, 0755); err != nil {
		return err
	}
	_ = os.Chmod(webDir, 0755)
	webMountSrc := filepath.Join(compCur, "scripts", "web-mount.sh")
	if st, err := os.Stat(webMountSrc); err == nil && st.Mode().IsRegular() {
		if err := copyFileMode(webMountSrc, filepath.Join(webDir, "mount.sh"), 0700); err != nil {
			return err
		}
	}
	for mf := range metaAssetFiles {
		for _, base := range []string{filepath.Join(compCur, "meta"), filepath.Join(compCur, "web-extension")} {
			src := filepath.Join(base, mf)
			if st, err := os.Stat(src); err == nil && st.Mode().IsRegular() {
				if err := copyFileMode(src, filepath.Join(webDir, mf), 0600); err != nil {
					return err
				}
				break
			}
		}
	}

	clashDir := a.root
	if clashDir == "" {
		clashDir = filepath.Join(a.dataBaseDir(), "u60-clash")
	}
	clashUISrc := filepath.Join(compCur, "clash-ui", "ui")
	if st, err := os.Stat(clashUISrc); err == nil && st.IsDir() {
		_ = os.Chmod(clashDir, 0755)
		clashUIDst := filepath.Join(clashDir, "ui")
		if err := replaceDirAtomic(clashUISrc, clashUIDst); err != nil {
			return err
		}
		if err := normalizePublicTreePerms(clashUIDst); err != nil {
			return err
		}
	}
	clashExSrc := filepath.Join(compCur, "clash-ui", "config.example.yaml")
	if st, err := os.Stat(clashExSrc); err == nil && st.Mode().IsRegular() {
		_ = copyFileMode(clashExSrc, filepath.Join(clashDir, "config.example.yaml"), 0600)
	}

	webPubSrc := filepath.Join(compCur, "web-public")
	webPubDst := filepath.Join(webDir, "public")
	if st, err := os.Stat(webPubSrc); err == nil && st.IsDir() {
		_ = normalizePublicTreePerms(webPubSrc)
		mountScript := filepath.Join(webDir, "mount.sh")
		_, mountExists := os.Stat(mountScript)
		if a.isLiveDeviceEnv() && mountExists == nil {
			ctxStop, cancelStop := context.WithTimeout(context.Background(), 8*time.Second)
			errStop := exec.CommandContext(ctxStop, "sh", mountScript, "stop").Run()
			cancelStop()
			if errStop != nil {
				return errors.New("卸载网页 overlay 失败，无法安全替换静态资源")
			}
			if err := replaceDirAtomic(webPubSrc, webPubDst); err != nil {
				_ = normalizePublicTreePerms(webPubDst)
				ctxRecover, cancelRecover := context.WithTimeout(context.Background(), 8*time.Second)
				_ = exec.CommandContext(ctxRecover, "sh", mountScript, "start").Run()
				cancelRecover()
				return err
			}
			if err := normalizePublicTreePerms(webPubDst); err != nil {
				return err
			}
			_ = os.Chmod(webDir, 0755)
			ctxStart, cancelStart := context.WithTimeout(context.Background(), 8*time.Second)
			errStart := exec.CommandContext(ctxStart, "sh", mountScript, "start").Run()
			cancelStart()
			if errStart != nil {
				return errors.New("重新挂载网页 overlay 失败")
			}
		} else {
			if err := replaceDirAtomic(webPubSrc, webPubDst); err != nil {
				return err
			}
			if err := normalizePublicTreePerms(webPubDst); err != nil {
				return err
			}
			_ = os.Chmod(webDir, 0755)
		}
	}
	return nil
}

func (a *App) pruneAllSlotFamilies() {
	rt := a.runtimeBaseDir()
	families := []string{
		filepath.Join(rt, "companion"),
		filepath.Join(rt, "engines", "mihomo"),
		filepath.Join(rt, "engines", "tailscale"),
		filepath.Join(rt, "engines", "lpac"),
		filepath.Join(rt, "rules"),
	}
	for _, fam := range families {
		cur := slotVersion(fam, "current")
		prev := slotVersion(fam, "previous")
		entries, err := os.ReadDir(filepath.Join(fam, "versions"))
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() || ent.Name() == cur || ent.Name() == prev {
				continue
			}
			_ = os.RemoveAll(filepath.Join(fam, "versions", ent.Name()))
		}
	}
	_ = os.RemoveAll(filepath.Join(rt, "staging"))
	_ = os.MkdirAll(filepath.Join(rt, "staging"), 0700)

	cacheDir := filepath.Join(rt, "cache")
	if entries, err := os.ReadDir(cacheDir); err == nil {
		for _, ent := range entries {
			name := ent.Name()
			if strings.HasSuffix(name, ".blob") || strings.HasSuffix(name, ".blob.part") {
				_ = os.Remove(filepath.Join(cacheDir, name))
			}
		}
	}

	upgBackups := filepath.Join(a.dataBaseDir(), "u60-upgrade-backups")
	if entries, err := os.ReadDir(upgBackups); err == nil {
		for _, ent := range entries {
			_ = os.RemoveAll(filepath.Join(upgBackups, ent.Name()))
		}
		_ = os.Remove(upgBackups)
	}
}

// reconcileCurrentCompanionWebAssets ensures all patched stock web assets
// (including assets newly added in newer Companion releases, such as js/auth/home.js
// when staged by an older binary) are present and aligned in both the active
// Companion slot and the live overlay lowerdir.
func (a *App) reconcileCurrentCompanionWebAssets(variant string) (bool, error) {
	rt := a.runtimeBaseDir()
	compFamily := filepath.Join(rt, "companion")
	compCur := filepath.Join(compFamily, "current")
	if _, err := os.Stat(compCur); err != nil {
		return false, nil
	}

	var candidates []string
	if variant != "" {
		candidates = []string{variant}
	} else {
		probed := a.probeDeviceEnv().Variant
		if probed == "B31" || probed == "B28" {
			candidates = append(candidates, probed)
		}
		for _, fallback := range []string{"B31", "B28"} {
			if fallback != probed {
				candidates = append(candidates, fallback)
			}
		}
	}

	var matchedVariant, matchedStockDir string
	var matchedHashes map[string]string
	for _, cand := range candidates {
		expected, err := a.loadFactoryWebHashes(cand, compCur)
		if err != nil {
			continue
		}
		stockDir, err := a.locateStockWebDir(expected)
		if err != nil {
			continue
		}
		matchedVariant = cand
		matchedHashes = expected
		matchedStockDir = stockDir
		break
	}
	if matchedHashes == nil {
		return false, errors.New("未找到与当前固件指纹匹配的原厂网页基线")
	}

	cacheTag := slotVersion(compFamily, "current")
	if cacheTag == "" {
		cacheTag = readSlotReceipt(compCur).Version
	}
	if cacheTag == "" {
		cacheTag = "20261211-dualsim-1"
	}

	webDir := filepath.Join(a.dataBaseDir(), "u60-web")
	webPubSlot := filepath.Join(compCur, "web-public")
	if err := os.MkdirAll(webPubSlot, 0755); err != nil {
		return false, err
	}
	targetDirs := []string{webPubSlot}
	webPubLive := filepath.Join(webDir, "public")
	if st, err := os.Stat(webPubLive); err == nil && st.IsDir() {
		targetDirs = append(targetDirs, webPubLive)
	}

	changed := false
	for _, asset := range orderedStockAssets(matchedHashes) {
		raw, err := os.ReadFile(filepath.Join(matchedStockDir, asset))
		if err != nil {
			return changed, err
		}
		patched, err := patchWebAsset(asset, raw, matchedHashes[asset], cacheTag)
		if err != nil {
			return changed, err
		}
		for _, dir := range targetDirs {
			target := filepath.Join(dir, asset)
			if cur, err := os.ReadFile(target); err == nil && bytes.Equal(cur, patched) {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return changed, err
			}
			if err := atomicWrite(target, patched, 0644); err != nil {
				return changed, err
			}
			changed = true
		}
	}

	manifestName := "factory-web.sha256"
	if matchedVariant == "B31" {
		manifestName = "factory-web-B31.sha256"
	}
	var manifestBytes []byte
	for _, src := range []string{
		filepath.Join(compCur, "meta", manifestName),
		filepath.Join(compCur, "web-extension", manifestName),
		filepath.Join(webDir, manifestName),
	} {
		if b, err := os.ReadFile(src); err == nil && len(b) > 0 && len(b) <= 8192 {
			manifestBytes = b
			break
		}
	}
	if len(manifestBytes) > 0 {
		dstSums := filepath.Join(webDir, "factory.sha256")
		curSums, err := os.ReadFile(dstSums)
		if err != nil || !bytes.Equal(curSums, manifestBytes) {
			if err := os.MkdirAll(webDir, 0755); err != nil {
				return changed, err
			}
			if err := atomicWrite(dstSums, manifestBytes, 0600); err != nil {
				return changed, err
			}
			changed = true
		}
	}

	if changed {
		for _, dir := range targetDirs {
			if err := normalizePublicTreePerms(dir); err != nil {
				return changed, err
			}
		}
	}
	return changed, nil
}

func runReconcileWeb(args []string) int {
	fs := flag.NewFlagSet("reconcile-web", flag.ContinueOnError)
	dataRoot := fs.String("data-root", "/data", "data root directory")
	tmpRoot := fs.String("tmp-root", "/tmp", "tmp root directory")
	stockDir := fs.String("stock-dir", "", "pristine stock web directory")
	variant := fs.String("variant", "", "optional device variant override (B28|B31)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	a := &App{
		dataRoot:    *dataRoot,
		tmpRoot:     *tmpRoot,
		root:        filepath.Join(*dataRoot, "u60-clash"),
		panelDir:    filepath.Join(*dataRoot, "u60-panel"),
		stockWebDir: *stockDir,
	}
	if _, err := a.reconcileCurrentCompanionWebAssets(*variant); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	return 0
}
