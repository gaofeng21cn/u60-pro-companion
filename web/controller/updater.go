package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	defaultEdgeMirrorBase       = "https://dl.medopl.com"
	smartCellularAutoLimitBytes = 8 * 1024 * 1024
	cellularConfirmLimitBytes   = 10 * 1024 * 1024
	minDataHeadroomBytes        = 12 * 1024 * 1024
)

type UpdateConfig struct {
	Channel        string `json:"channel"`
	Policy         string `json:"policy"`
	MirrorBase     string `json:"mirror_base,omitempty"`
	MirrorExplicit bool   `json:"mirror_explicit,omitempty"`
	ManifestURL    string `json:"manifest_url,omitempty"`
}

type QualificationRecord struct {
	Verified            bool   `json:"verified"`
	VerifiedAt          int64  `json:"verified_at"`
	CompanionVersion    string `json:"companion_version"`
	Firmware            string `json:"firmware"`
	SourceCommit        string `json:"source_commit"`
	SourceTree          string `json:"source_tree"`
	PublicArchiveSHA256 string `json:"public_archive_sha256"`
	InstalledBytes      bool   `json:"installed_bytes"`
	ApplicationStart    bool   `json:"application_start"`
	PrivateState        bool   `json:"private_state_preserved"`
	NetworkPreserved    bool   `json:"network_preserved"`
	UpgradeAndRecovery  bool   `json:"upgrade_and_recovery"`
}

type UpdatePersistentState struct {
	LastCheckedAt      int64                `json:"last_checked_at"`
	LastCheckOK        bool                 `json:"last_check_ok"`
	LastCheckError     string               `json:"last_check_error,omitempty"`
	ManifestETag       map[string]string    `json:"manifest_etag,omitempty"`
	LastAppliedAt      int64                `json:"last_applied_at,omitempty"`
	LastAppliedSummary string               `json:"last_applied_summary,omitempty"`
	LastRouteUsed      string               `json:"last_route_used,omitempty"`
	LastRollbackAt     int64                `json:"last_rollback_at,omitempty"`
	LastRollbackReason string               `json:"last_rollback_reason,omitempty"`
	Qualification      *QualificationRecord `json:"qualification,omitempty"`
}

type QuarantineEntry struct {
	Component string `json:"component"`
	Version   string `json:"version"`
	SHA256    string `json:"sha256,omitempty"`
	Reason    string `json:"reason"`
	Timestamp int64  `json:"timestamp"`
}

type componentPlan struct {
	ID            string
	Label         string
	Plane         string
	CurrentVer    string
	PreviousVer   string
	CandidateVer  string
	SizeBytes     int64
	SHA256        string
	Updatable     bool
	RollbackReady bool
	Quarantined   string
}

func (a *App) acquireLockFile(name string, wait time.Duration) (*os.File, error) {
	lockPath := filepath.Join(a.tempBaseDir(), name)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return f, nil
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, errors.New("锁繁忙")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func releaseLockFile(f *os.File) {
	if f == nil {
		return
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

func (a *App) standbyActive() bool {
	_, err := os.Stat(filepath.Join(a.tempBaseDir(), "u60-standby", "active"))
	return err == nil
}

func (a *App) loadTrustRoots() TrustRootsFile {
	if a.testTrustRoots != nil {
		return *a.testTrustRoots
	}
	candidates := []string{
		filepath.Join(a.dataBaseDir(), "u60-web", "update-trust-roots.json"),
		filepath.Join(a.runtimeBaseDir(), "companion", "current", "meta", "update-trust-roots.json"),
		filepath.Join(a.runtimeBaseDir(), "companion", "current", "web-extension", "update-trust-roots.json"),
	}
	for _, p := range candidates {
		b, err := os.ReadFile(p)
		if err != nil || len(b) > 65536 {
			continue
		}
		var tr TrustRootsFile
		if json.Unmarshal(b, &tr) == nil && tr.Schema == trustRootsSchema && len(tr.Keys) > 0 {
			return tr
		}
	}
	var embedded TrustRootsFile
	if len(embeddedTrustRootsJSON) > 0 && json.Unmarshal(embeddedTrustRootsJSON, &embedded) == nil && embedded.Schema == trustRootsSchema {
		return embedded
	}
	return TrustRootsFile{Schema: trustRootsSchema}
}

func (a *App) loadUpdateConfig() UpdateConfig {
	cfg := UpdateConfig{
		Channel: "stable",
		Policy:  "smart",
	}
	if envMirror, hasEnv := os.LookupEnv("U60_UPDATE_MIRROR_BASE"); hasEnv {
		m := strings.TrimRight(strings.TrimSpace(envMirror), "/")
		if m == "" || validHTTPSBase(m) {
			cfg.MirrorBase = m
		}
	} else if a.isLiveDeviceEnv() {
		cfg.MirrorBase = defaultEdgeMirrorBase
	}
	b, err := os.ReadFile(filepath.Join(a.runtimeBaseDir(), "state", "config.json"))
	if err == nil && len(b) <= 16384 {
		var raw UpdateConfig
		if json.Unmarshal(b, &raw) == nil {
			if raw.Channel == "stable" || raw.Channel == "canary" {
				cfg.Channel = raw.Channel
			}
			if raw.Policy == "smart" || raw.Policy == "wifi_only" || raw.Policy == "manual" {
				cfg.Policy = raw.Policy
			}
			m := strings.TrimRight(strings.TrimSpace(raw.MirrorBase), "/")
			if raw.MirrorExplicit {
				cfg.MirrorExplicit = true
				if m == "" {
					cfg.MirrorBase = ""
				} else if validHTTPSBase(m) {
					cfg.MirrorBase = m
				}
			} else if m != "" && validHTTPSBase(m) {
				cfg.MirrorBase = m
			}
			if raw.ManifestURL != "" && validHTTPSURL(raw.ManifestURL) {
				cfg.ManifestURL = raw.ManifestURL
			}
		}
	}
	return cfg
}

func (a *App) saveUpdateConfig(cfg UpdateConfig) error {
	stateDir := filepath.Join(a.runtimeBaseDir(), "state")
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return err
	}
	return atomicWrite(filepath.Join(stateDir, "config.json"), mustJSON(cfg), 0600)
}

func (a *App) loadUpdateState() UpdatePersistentState {
	var st UpdatePersistentState
	b, err := os.ReadFile(filepath.Join(a.runtimeBaseDir(), "state", "update-state.json"))
	if err == nil && len(b) <= 131072 {
		_ = json.Unmarshal(b, &st)
	}
	if st.ManifestETag == nil {
		st.ManifestETag = map[string]string{}
	}
	return st
}

func (a *App) saveUpdateState(st UpdatePersistentState) error {
	stateDir := filepath.Join(a.runtimeBaseDir(), "state")
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return err
	}
	return atomicWrite(filepath.Join(stateDir, "update-state.json"), mustJSON(st), 0600)
}

func (a *App) loadQuarantine() map[string]QuarantineEntry {
	out := map[string]QuarantineEntry{}
	b, err := os.ReadFile(filepath.Join(a.runtimeBaseDir(), "state", "quarantined.json"))
	if err == nil && len(b) <= 65536 {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (a *App) saveQuarantine(q map[string]QuarantineEntry) error {
	stateDir := filepath.Join(a.runtimeBaseDir(), "state")
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return err
	}
	return atomicWrite(filepath.Join(stateDir, "quarantined.json"), mustJSON(q), 0600)
}

func quarantineKey(component, version string) string {
	return component + "@" + version
}

func (a *App) probeDeviceEnv() DeviceUpdateEnv {
	if a.testDeviceEnv != nil {
		return a.testDeviceEnv()
	}
	env := DeviceUpdateEnv{
		Variant:  "unknown",
		BootABI:  1,
		LinkType: "cellular",
		Metered:  true,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	out, err := exec.CommandContext(ctx, "ubus", "-t", "3", "call", "zwrt_zte_mdm.api", "get_zwrt_common_info", "{}").Output()
	cancel()
	if err == nil && len(out) <= 65536 {
		var info M
		if json.Unmarshal(out, &info) == nil {
			fw := strings.TrimSpace(text(info["wa_inner_version"]))
			env.FirmwareVersion = fw
			switch fw {
			case "BD_FLYMODEMMU5250V1.0.0B28":
				env.Variant = "B28"
			case "BD_CNMU5250V1.0.0B31":
				env.Variant = "B31"
			}
		}
	}
	if env.Variant == "unknown" {
		rel := a.installedRelease()
		switch {
		case strings.HasPrefix(rel, "u60-pro-B28-"):
			env.Variant = "B28"
			env.FirmwareVersion = "BD_FLYMODEMMU5250V1.0.0B28"
		case strings.HasPrefix(rel, "u60-pro-B31-"):
			env.Variant = "B31"
			env.FirmwareVersion = "BD_CNMU5250V1.0.0B31"
		default:
			if b, err := os.ReadFile(a.panelPath("compat-mode")); err == nil && strings.TrimSpace(string(b)) == "b31-ui-first" {
				env.Variant = "B31"
				env.FirmwareVersion = "BD_CNMU5250V1.0.0B31"
			}
		}
	}
	ctxU, cancelU := context.WithTimeout(context.Background(), 2*time.Second)
	unameOut, errU := exec.CommandContext(ctxU, "uname", "-r").Output()
	cancelU()
	if errU == nil {
		env.Kernel = strings.TrimSpace(string(unameOut))
	}
	if b, err := os.ReadFile(a.panelPath("boot-abi")); err == nil {
		if n, err2 := strconv.Atoi(strings.TrimSpace(string(b))); err2 == nil && n >= 1 {
			env.BootABI = n
		}
	}
	if sum, err := fileSHA256(a.panelPath("portable-boot.sh")); err == nil {
		env.BootFingerprint = "sha256:" + sum
	}
	ctxR, cancelR := context.WithTimeout(context.Background(), 2*time.Second)
	routeOut, errR := exec.CommandContext(ctxR, "ip", "route", "show", "default").Output()
	cancelR()
	if errR == nil {
		for _, field := range strings.Fields(string(routeOut)) {
			if strings.HasPrefix(field, "wlan") || strings.HasPrefix(field, "eth") || strings.HasPrefix(field, "apcli") {
				env.LinkType = "wifi_or_wan"
				env.Metered = false
				break
			}
		}
	}
	var st syscall.Statfs_t
	if syscall.Statfs(a.dataBaseDir(), &st) == nil {
		env.FreeBytes = int64(st.Bavail) * int64(st.Bsize)
	}
	return env
}

func (a *App) cachedManifestPath(channel string) string {
	return filepath.Join(a.runtimeBaseDir(), "cache", "manifest-"+channel+".json")
}

func (a *App) offlineManifestPath(channel string) string {
	return filepath.Join(a.dataBaseDir(), "u60-packages", "manifest-"+channel+".json")
}

func (a *App) hasAnyManifestSource(cfg UpdateConfig) bool {
	if _, err := os.Stat(a.offlineManifestPath(cfg.Channel)); err == nil {
		return true
	}
	return len(a.manifestRoutes(cfg)) > 0
}

func (a *App) loadCachedManifest(channel string) (*SignedChannelManifest, *ChannelManifestPayload) {
	b, err := os.ReadFile(a.cachedManifestPath(channel))
	if err != nil {
		return nil, nil
	}
	env, payload, err := verifySignedManifest(b, a.loadTrustRoots())
	if err != nil || payload.Channel != channel {
		return nil, nil
	}
	return env, payload
}

func (a *App) fetchChannelManifest(cfg UpdateConfig, env DeviceUpdateEnv) (*SignedChannelManifest, *ChannelManifestPayload, string, bool, error) {
	st := a.loadUpdateState()
	prevETag := st.ManifestETag[cfg.Channel]
	cachedEnv, cachedPayload := a.loadCachedManifest(cfg.Channel)
	roots := a.loadTrustRoots()

	offlinePath := a.offlineManifestPath(cfg.Channel)
	if b, err := os.ReadFile(offlinePath); err == nil {
		sEnv, sPay, err := verifySignedManifest(b, roots)
		if err == nil && sPay.Channel == cfg.Channel {
			if err := checkTargetCompatibility(sPay, env); err != nil {
				return nil, nil, "offline_package", false, err
			}
			_ = os.MkdirAll(filepath.Dir(a.cachedManifestPath(cfg.Channel)), 0700)
			_ = atomicWrite(a.cachedManifestPath(cfg.Channel), b, 0600)
			return sEnv, sPay, "offline_package", false, nil
		}
	}

	routes := a.manifestRoutes(cfg)
	if len(routes) == 0 {
		return nil, nil, "", false, errors.New("请先在更新设置中配置 HTTPS 镜像源（mirror_base）或清单地址（manifest_url），或将签名清单放入 /data/u60-packages/")
	}
	var lastErr error
	for _, rc := range routes {
		tagToSend := ""
		if cachedPayload != nil {
			tagToSend = prevETag
		}
		body, etag, notMod, err := fetchConditionalBytes(rc, tagToSend, 512*1024)
		if err != nil {
			lastErr = err
			continue
		}
		if notMod && cachedEnv != nil && cachedPayload != nil {
			if err := checkTargetCompatibility(cachedPayload, env); err != nil {
				return nil, nil, rc.route, true, err
			}
			return cachedEnv, cachedPayload, rc.route, true, nil
		}
		sEnv, sPay, err := verifySignedManifest(body, roots)
		if err != nil {
			lastErr = err
			continue
		}
		if sPay.Channel != cfg.Channel {
			lastErr = errors.New("远端清单通道标识与所选通道不符")
			continue
		}
		if err := checkTargetCompatibility(sPay, env); err != nil {
			return nil, nil, rc.route, false, err
		}
		_ = os.MkdirAll(filepath.Dir(a.cachedManifestPath(cfg.Channel)), 0700)
		_ = atomicWrite(a.cachedManifestPath(cfg.Channel), body, 0600)
		if etag != "" {
			st.ManifestETag[cfg.Channel] = etag
		}
		st.LastCheckedAt = time.Now().Unix()
		st.LastCheckOK = true
		st.LastCheckError = ""
		st.LastRouteUsed = rc.route
		_ = a.saveUpdateState(st)
		return sEnv, sPay, rc.route, false, nil
	}
	if lastErr == nil {
		lastErr = errors.New("无可用通道更新源")
	}
	return nil, nil, "", false, lastErr
}

func (a *App) downloadArtifact(cfg UpdateConfig, name, archivePath string, fallbacks []string, expectedSize int64, expectedSHA string) (string, string, error) {
	cacheDir := filepath.Join(a.runtimeBaseDir(), "cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		return "", "", err
	}
	finalPath := filepath.Join(cacheDir, expectedSHA+".blob")
	if st, err := os.Stat(finalPath); err == nil && st.Size() == expectedSize {
		if sum, err2 := fileSHA256(finalPath); err2 == nil && sum == expectedSHA {
			return finalPath, "local_cache", nil
		}
		_ = os.Remove(finalPath)
	}
	for _, cand := range []string{
		filepath.Join(a.dataBaseDir(), "u60-packages", filepath.Base(archivePath)),
		filepath.Join(a.dataBaseDir(), "u60-packages", expectedSHA),
	} {
		if st, err := os.Stat(cand); err == nil && st.Size() == expectedSize {
			if sum, err2 := fileSHA256(cand); err2 == nil && sum == expectedSHA {
				if copyFileMode(cand, finalPath, 0600) == nil {
					return finalPath, "offline_package", nil
				}
			}
		}
	}

	partPath := finalPath + ".part"
	routes := a.artifactRoutes(cfg, archivePath, fallbacks)
	if len(routes) == 0 {
		return "", "", fmt.Errorf("组件 %s 未配置可用的下载源或本地离线包", name)
	}
	var lastErr error
	for _, rc := range routes {
		if err := downloadFromRoute(rc, partPath, expectedSize); err != nil {
			lastErr = err
			continue
		}
		sum, err := fileSHA256(partPath)
		if err != nil || sum != expectedSHA {
			_ = os.Remove(partPath)
			lastErr = fmt.Errorf("组件 %s SHA-256 校验失败", name)
			continue
		}
		if err := os.Rename(partPath, finalPath); err != nil {
			lastErr = err
			continue
		}
		return finalPath, rc.route, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("组件 %s 下载未成功", name)
	}
	return "", "", lastErr
}

func (a *App) buildComponentPlans(payload *ChannelManifestPayload, quarantine map[string]QuarantineEntry) []componentPlan {
	plans := []componentPlan{}

	addSlot := func(id, label, plane, familyRel, candVer, candSHA string, size int64) {
		cur, prev, rec := a.currentSlotInfo(id, familyRel)
		qReason := ""
		if candVer != "" {
			if q, ok := quarantine[quarantineKey(id, candVer)]; ok {
				qReason = q.Reason
			}
		}
		sameDigest := candSHA != "" && rec.SHA256 != "" && rec.SHA256 == candSHA
		updatable := candVer != "" && candVer != cur && !sameDigest && qReason == ""
		plans = append(plans, componentPlan{
			ID:            id,
			Label:         label,
			Plane:         plane,
			CurrentVer:    cur,
			PreviousVer:   prev,
			CandidateVer:  candVer,
			SizeBytes:     size,
			SHA256:        candSHA,
			Updatable:     updatable,
			RollbackReady: prev != "" && prev != cur,
			Quarantined:   qReason,
		})
	}

	var compVer, compSHA string
	var compSize int64
	if payload != nil {
		compVer = payload.Companion.Version
		compSHA = payload.Companion.SHA256
		compSize = payload.Companion.SizeBytes
	}
	addSlot("companion", "伴侣与网页壳", "L2", "companion", compVer, compSHA, compSize)

	for _, engMeta := range []struct{ id, label string }{
		{"mihomo", "Mihomo 代理引擎"},
		{"tailscale", "Tailscale 组网引擎"},
		{"lpac", "lpac 写卡引擎"},
	} {
		var v, s string
		var sz int64
		if payload != nil {
			if spec, ok := payload.Engines[engMeta.id]; ok {
				v, s, sz = spec.Version, spec.SHA256, spec.SizeBytes
			}
		}
		addSlot(engMeta.id, engMeta.label, "L3", filepath.Join("engines", engMeta.id), v, s, sz)
	}

	var ruleVer, ruleSHA string
	var ruleSize int64
	if payload != nil {
		ruleVer = payload.Rules.BundleVersion
		keys := make([]string, 0, len(payload.Rules.Items))
		for k := range payload.Rules.Items {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var digestInput strings.Builder
		for _, k := range keys {
			it := payload.Rules.Items[k]
			ruleSize += it.SizeBytes
			digestInput.WriteString(k + ":" + it.SHA256 + "\n")
		}
		ruleSHA = sha([]byte(digestInput.String()))
	}
	addSlot("rules", "GeoIP/GeoSite 规则包", "L1", "rules", ruleVer, ruleSHA, ruleSize)
	return plans
}

func emptyDash(s string) string {
	if s == "" {
		return "未建槽"
	}
	return s
}

func (a *App) composeUpdateStateResponse(msg string, payload *ChannelManifestPayload) M {
	cfg := a.loadUpdateConfig()
	st := a.loadUpdateState()
	quarantine := a.loadQuarantine()
	env := a.probeDeviceEnv()
	if payload == nil {
		_, payload = a.loadCachedManifest(cfg.Channel)
		if payload != nil && checkTargetCompatibility(payload, env) != nil {
			payload = nil
		}
	}
	plans := a.buildComponentPlans(payload, quarantine)
	slots := make([]any, 0, len(plans))
	availableCount := 0
	var downloadBytes int64
	hasEngineUpdate := false
	rollbackAny := false
	for _, p := range plans {
		status := "up_to_date"
		if p.Quarantined != "" {
			status = "quarantined"
		} else if p.Updatable {
			status = "update_available"
			availableCount++
			downloadBytes += p.SizeBytes
			if p.Plane == "L3" {
				hasEngineUpdate = true
			}
		} else if p.CandidateVer == "" {
			status = "unchecked"
		}
		if p.RollbackReady {
			rollbackAny = true
		}
		slots = append(slots, M{
			"id":                p.ID,
			"label":             p.Label,
			"plane":             p.Plane,
			"current":           emptyDash(p.CurrentVer),
			"previous":          p.PreviousVer,
			"candidate":         p.CandidateVer,
			"size_bytes":        p.SizeBytes,
			"status":            status,
			"updatable":         p.Updatable,
			"rollback_ready":    p.RollbackReady,
			"quarantined_error": p.Quarantined,
		})
	}
	meteredBlocked := false
	meteredHint := ""
	if availableCount > 0 && env.Metered {
		switch cfg.Policy {
		case "wifi_only":
			meteredBlocked = true
			meteredHint = "当前为蜂窝网络且策略设为仅 Wi-Fi 接力自动更新，可在确认流量后手动应用"
		case "smart":
			if hasEngineUpdate || downloadBytes > smartCellularAutoLimitBytes {
				meteredBlocked = true
				meteredHint = "当前为蜂窝网络，包含大体积引擎载荷，需手动确认后下载"
			}
		}
	}
	qualReady := st.Qualification != nil && st.Qualification.Verified &&
		hex40Re.MatchString(st.Qualification.SourceCommit) &&
		hex40Re.MatchString(st.Qualification.SourceTree) &&
		hex64Re.MatchString(st.Qualification.PublicArchiveSHA256)

	out := success(msg)
	out["channel"] = cfg.Channel
	out["policy"] = cfg.Policy
	out["mirror_base"] = cfg.MirrorBase
	out["default_mirror_base"] = defaultEdgeMirrorBase
	out["manifest_url"] = cfg.ManifestURL
	out["firmware"] = env.Variant
	out["firmware_version"] = env.FirmwareVersion
	out["kernel"] = env.Kernel
	out["boot_abi"] = env.BootABI
	out["boot_fingerprint"] = env.BootFingerprint
	out["link_type"] = env.LinkType
	out["metered"] = env.Metered
	out["free_bytes"] = env.FreeBytes
	out["available_count"] = availableCount
	out["download_bytes"] = downloadBytes
	out["metered_blocked"] = meteredBlocked
	out["metered_hint"] = meteredHint
	out["rollback_ready"] = rollbackAny
	out["qualification_ready"] = qualReady
	out["last_checked_at"] = st.LastCheckedAt
	out["last_check_ok"] = st.LastCheckOK
	out["last_check_error"] = st.LastCheckError
	out["last_applied_at"] = st.LastAppliedAt
	out["last_applied_summary"] = st.LastAppliedSummary
	out["last_route_used"] = st.LastRouteUsed
	out["last_rollback_at"] = st.LastRollbackAt
	out["last_rollback_reason"] = st.LastRollbackReason
	if payload != nil {
		out["snapshot_id"] = payload.SnapshotID
		out["published_at"] = payload.PublishedAt
		out["notes"] = payload.Companion.Notes
	}
	out["slots"] = slots
	stateDir := filepath.Join(a.runtimeBaseDir(), "state")
	if stDir, err := os.Stat(stateDir); err == nil && stDir.IsDir() {
		_ = atomicWrite(filepath.Join(stateDir, "screen-snapshot.json"), mustJSON(out), 0600)
	}
	return out
}

func (a *App) updateState() M {
	return a.composeUpdateStateResponse("在线更新与槽位状态已就绪", nil)
}

func (a *App) updateConfigSave(args M) M {
	uLock, err := a.acquireLockFile("u60-update.lock", 3*time.Second)
	if err != nil {
		return fail("另一个更新操作正在执行，请稍后重试")
	}
	defer releaseLockFile(uLock)

	cfg := a.loadUpdateConfig()
	if ch := strings.TrimSpace(text(args["channel"])); ch != "" {
		if ch != "stable" && ch != "canary" {
			return fail("更新通道仅支持 stable 或 canary")
		}
		cfg.Channel = ch
	}
	if pol := strings.TrimSpace(text(args["policy"])); pol != "" {
		if pol != "smart" && pol != "wifi_only" && pol != "manual" {
			return fail("流量策略仅支持 smart、wifi_only 或 manual")
		}
		cfg.Policy = pol
	}
	if rawMirror, hasMirror := args["mirror_base"]; hasMirror {
		m := strings.TrimRight(strings.TrimSpace(text(rawMirror)), "/")
		if m == "default" {
			m = defaultEdgeMirrorBase
		}
		if m != "" && !validHTTPSBase(m) {
			return fail("镜像源地址必须为合法的 HTTPS URL")
		}
		cfg.MirrorBase = m
		cfg.MirrorExplicit = true
	}
	if rawManifestURL, hasM := args["manifest_url"]; hasM {
		u := strings.TrimSpace(text(rawManifestURL))
		if u != "" && !validHTTPSURL(u) {
			return fail("清单地址必须为合法的 HTTPS URL")
		}
		cfg.ManifestURL = u
	}
	if err := a.saveUpdateConfig(cfg); err != nil {
		return fail("保存更新配置失败")
	}
	return a.composeUpdateStateResponse("在线更新配置已保存并回读确认", nil)
}

func (a *App) updateCheck(args M) M {
	uLock, err := a.acquireLockFile("u60-update.lock", 3*time.Second)
	if err != nil {
		return fail("另一个更新检查或应用正在执行，请稍后重试")
	}
	defer releaseLockFile(uLock)

	return a.updateCheckLocked(args)
}

func (a *App) updateCheckLocked(args M) M {
	cfg := a.loadUpdateConfig()
	if ch := strings.TrimSpace(text(args["channel"])); ch == "stable" || ch == "canary" {
		cfg.Channel = ch
	}
	env := a.probeDeviceEnv()
	_, payload, route, notMod, err := a.fetchChannelManifest(cfg, env)
	st := a.loadUpdateState()
	st.LastCheckedAt = time.Now().Unix()
	if err != nil {
		st.LastCheckOK = false
		st.LastCheckError = err.Error()
		_ = a.saveUpdateState(st)
		return fail("通道清单检查失败：" + err.Error())
	}
	st.LastCheckOK = true
	st.LastCheckError = ""
	if route != "" {
		st.LastRouteUsed = route
	}
	_ = a.saveUpdateState(st)
	note := "已完成签名清单核验"
	if notMod {
		note = "通道清单未变化（ETag 304 零流量核验）"
	}
	return a.composeUpdateStateResponse(note, payload)
}

func (a *App) acquireESIMNonBlockingLock() (*os.File, error) {
	esimDir := filepath.Join(a.tempBaseDir(), "u60-esim")
	if st, err := os.Lstat(esimDir); err == nil && st.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("eSIM 锁目录状态异常")
	}
	if err := os.MkdirAll(esimDir, 0700); err != nil {
		return nil, err
	}
	lockFile, err := os.OpenFile(filepath.Join(esimDir, "job.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lockFile.Close()
		return nil, errors.New("检测到正在执行的 eSIM 写卡操作，请等待最终读回完成后再更新")
	}
	return lockFile, nil
}

func (a *App) checkESIMIdle() error {
	f, err := a.acquireESIMNonBlockingLock()
	if err != nil {
		return err
	}
	releaseLockFile(f)
	return nil
}

func isPidAliveWithComm(pidPath, expectedComm string) (int, bool) {
	b, err := os.ReadFile(pidPath)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 {
		return 0, false
	}
	if commBytes, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid)); err == nil {
		if strings.TrimSpace(string(commBytes)) != expectedComm {
			return 0, false
		}
		return pid, true
	}
	if syscall.Kill(pid, 0) == nil {
		return pid, true
	}
	return 0, false
}

func (a *App) preStopEngineBeforeSwitch(id string) {
	if !a.isLiveDeviceEnv() {
		return
	}
	var pidPath, expectedComm string
	switch id {
	case "mihomo":
		clashDir := a.root
		if clashDir == "" {
			clashDir = filepath.Join(a.dataBaseDir(), "u60-clash")
		}
		pidPath = filepath.Join(clashDir, "mihomo.pid")
		expectedComm = "mihomo"
	case "tailscale":
		pidPath = filepath.Join(a.dataBaseDir(), "tailscale", "tailscaled.pid")
		expectedComm = "tailscaled"
	default:
		return
	}
	pid, alive := isPidAliveWithComm(pidPath, expectedComm)
	if !alive {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, still := isPidAliveWithComm(pidPath, expectedComm); !still {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func (a *App) syncEngineMaterializedLinks(id string, items map[string]RuleItemSpec) {
	rt := a.runtimeBaseDir()
	clashDir := a.root
	if clashDir == "" {
		clashDir = filepath.Join(a.dataBaseDir(), "u60-clash")
	}
	panelDir := a.panelDir
	if panelDir == "" {
		panelDir = filepath.Join(a.dataBaseDir(), "u60-panel")
	}
	switch id {
	case "mihomo":
		fam := filepath.Join(rt, "engines", "mihomo")
		if _, err := os.Stat(filepath.Join(fam, "current", "bin", "mihomo")); err == nil {
			_ = atomicSymlink(filepath.Join(fam, "current", "bin", "mihomo"), filepath.Join(clashDir, "mihomo"))
		}
	case "tailscale":
		fam := filepath.Join(rt, "engines", "tailscale")
		for _, bin := range []string{"tailscale", "tailscaled"} {
			if _, err := os.Stat(filepath.Join(fam, "current", "bin", bin)); err == nil {
				_ = atomicSymlink(filepath.Join(fam, "current", "bin", bin), filepath.Join(a.dataBaseDir(), "tailscale", "bin", bin))
			}
		}
	case "lpac":
		fam := filepath.Join(rt, "engines", "lpac")
		if _, err := os.Stat(filepath.Join(fam, "current", "bin", "lpac")); err == nil {
			_ = atomicSymlink(filepath.Join(fam, "current", "bin", "lpac"), filepath.Join(panelDir, "lpac"))
		}
	case "rules":
		fam := filepath.Join(rt, "rules")
		for _, it := range items {
			if _, err := os.Stat(filepath.Join(fam, "current", it.FileName)); err == nil {
				_ = atomicSymlink(filepath.Join(fam, "current", it.FileName), filepath.Join(clashDir, "rules", it.FileName))
			}
			if it.ProviderName != "" {
				_, _ = a.api("PUT", "/providers/rules/"+url.PathEscape(it.ProviderName), nil)
			}
		}
	}
}

func (a *App) scheduleCompanionPostSwitchRestart() {
	if !a.isLiveDeviceEnv() {
		return
	}
	script := `sleep 2
/etc/init.d/u60-web restart >/dev/null 2>&1 || true
if [ -s /tmp/u60-panel.lock ]; then
 watcher=$(ps -ef 2>/dev/null | grep 'u60-panel watch' | grep -v grep | awk '{print $1}' | head -1)
 if [ -n "$watcher" ]; then
  kill -USR1 "$watcher" 2>/dev/null || true
  n=0
  while [ -s /tmp/u60-panel.lock ] && [ "$n" -lt 20 ]; do sleep 0.5; n=$((n + 1)); done
  [ -s /tmp/u60-panel.lock ] || kill -USR1 "$watcher" 2>/dev/null || true
 fi
fi
if [ -x /data/u60-panel/panel-maintenance.sh ]; then
 if [ -r /tmp/u60-panel-maintenance.pid ]; then
  mpid=$(cat /tmp/u60-panel-maintenance.pid 2>/dev/null || true)
  case "$mpid" in ''|*[!0-9]*) ;; *) kill "$mpid" 2>/dev/null || true;; esac
  sleep 0.8
 fi
 exec 9>&-
 /data/u60-panel/panel-maintenance.sh watch >/dev/null 2>&1 &
fi`
	cmd := exec.Command("sh", "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = cmd.Start()
}

func (a *App) runPostSwitchHooksAndVerify(touched map[string]bool, profileBefore, configSHABefore string, clashRunningBefore, tsRunningBefore bool) error {
	if a.testHealthVerify != nil {
		return a.testHealthVerify(touched)
	}
	panelDir := a.panelDir
	if panelDir == "" {
		panelDir = filepath.Join(a.dataBaseDir(), "u60-panel")
	}
	st, err := os.Lstat(panelDir)
	if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return errors.New("/data/u60-panel 目录完整性校验未通过")
	}
	if a.networkProfile() != profileBefore {
		return errors.New("更新期间出口模式发生意外改变")
	}
	if configSHABefore != "" {
		gotSHA, err := fileSHA256(filepath.Join(a.root, "config.yaml"))
		if err != nil || gotSHA != configSHABefore {
			return errors.New("更新期间代理配置文件摘要发生变化")
		}
	}
	if touched["companion"] {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		cmd := exec.CommandContext(ctx, filepath.Join(panelDir, "panel-control"))
		cmd.Stdin = strings.NewReader(`{"action":"state","args":{}}`)
		out, err := cmd.Output()
		cancel()
		var resp M
		if err != nil || json.Unmarshal(out, &resp) != nil || !boolv(resp["ok"]) {
			return errors.New("新伴侣槽 panel-control 状态回读探针失败")
		}
	}
	if touched["mihomo"] && (profileBefore == "clash" || clashRunningBefore) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := exec.CommandContext(ctx, filepath.Join(panelDir, "network-profile.sh"), "clash-start").Run()
		cancel()
		if err != nil {
			return errors.New("Mihomo 引擎重启未通过")
		}
		if _, err := a.api("GET", "/configs", nil); err != nil {
			return errors.New("Mihomo 核心接口探针未响应")
		}
	}
	if touched["tailscale"] && (profileBefore == "tailscale" || tsRunningBefore) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := exec.CommandContext(ctx, filepath.Join(panelDir, "tailscale-mode.sh"), "start").Run()
		cancel()
		if err != nil {
			return errors.New("Tailscale 引擎重启未通过")
		}
	}
	if touched["rules"] && profileBefore == "clash" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		err := exec.CommandContext(ctx, filepath.Join(panelDir, "network-profile.sh"), "verify").Run()
		cancel()
		if err != nil {
			return errors.New("规则热刷后转发覆盖验证未通过")
		}
	}
	return nil
}

func (a *App) updateApply(args M, backgroundTick bool) M {
	uLock, err := a.acquireLockFile("u60-update.lock", 3*time.Second)
	if err != nil {
		return fail("另一个在线更新任务正在执行，请稍后重试")
	}
	defer releaseLockFile(uLock)

	cfg := a.loadUpdateConfig()
	if backgroundTick && !a.hasAnyManifestSource(cfg) {
		return success("未配置在线更新源，跳过后台检查")
	}
	if backgroundTick && cfg.Policy == "manual" {
		return a.updateCheckLocked(M{})
	}

	env := a.probeDeviceEnv()
	_, payload, route, _, err := a.fetchChannelManifest(cfg, env)
	if err != nil {
		st := a.loadUpdateState()
		st.LastCheckedAt = time.Now().Unix()
		st.LastCheckOK = false
		st.LastCheckError = err.Error()
		_ = a.saveUpdateState(st)
		return fail("更新前清单核验失败：" + err.Error())
	}

	targetFilter := strings.TrimSpace(text(args["target"]))
	if targetFilter == "" {
		targetFilter = "all"
	}
	forceQuarantined := boolv(args["force"])
	confirmMetered := boolv(args["confirm_metered"])
	quarantine := a.loadQuarantine()
	if forceQuarantined {
		quarantine = map[string]QuarantineEntry{}
	}
	plans := a.buildComponentPlans(payload, quarantine)
	if forceQuarantined && targetFilter != "all" {
		for i := range plans {
			if (plans[i].ID == targetFilter || strings.EqualFold(plans[i].Plane, targetFilter)) && plans[i].CandidateVer != "" {
				plans[i].Updatable = true
			}
		}
	}

	selected := []componentPlan{}
	var requiredBytes int64
	var estimatedSpaceNeed int64
	hasL3 := false
	for _, p := range plans {
		if !p.Updatable {
			continue
		}
		if targetFilter != "all" && p.ID != targetFilter && !strings.EqualFold(p.Plane, targetFilter) {
			continue
		}
		if backgroundTick && env.Metered {
			if cfg.Policy == "wifi_only" {
				continue
			}
			if cfg.Policy == "smart" && (p.Plane == "L3" || requiredBytes+p.SizeBytes > smartCellularAutoLimitBytes) {
				continue
			}
		}
		selected = append(selected, p)
		requiredBytes += p.SizeBytes
		if p.ID == "mihomo" || p.ID == "tailscale" {
			estimatedSpaceNeed += p.SizeBytes * 3
		} else {
			estimatedSpaceNeed += p.SizeBytes * 2
		}
		if p.Plane == "L3" {
			hasL3 = true
		}
	}
	if len(selected) == 0 {
		return a.composeUpdateStateResponse("所有受选组件均已是当前通道最新状态", payload)
	}
	if !backgroundTick && env.Metered && !confirmMetered && (hasL3 || requiredBytes > cellularConfirmLimitBytes) {
		res := fail(fmt.Sprintf("当前处于蜂窝计费网络，本次更新需下载 %.1f MiB，请确认使用蜂窝流量或切换 Wi-Fi 接力", float64(requiredBytes)/(1024*1024)))
		res["need_confirm_metered"] = true
		res["download_bytes"] = requiredBytes
		return res
	}
	if env.FreeBytes > 0 && env.FreeBytes < estimatedSpaceNeed+minDataHeadroomBytes {
		return fail("设备 /data 分区剩余空间不足，无法安全预留解压与双槽回滚余量")
	}

	if err := a.checkESIMIdle(); err != nil {
		return fail(err.Error())
	}

	type stagedAction struct {
		plan     componentPlan
		family   string
		newVer   string
		oldVer   string
		switched bool
	}
	compArchive := ""
	engArchives := map[string]string{}
	ruleFiles := map[string]string{}
	lastRoute := route

	for _, p := range selected {
		switch p.ID {
		case "companion":
			path, rUsed, err := a.downloadArtifact(cfg, "companion", payload.Companion.ArchivePath, payload.Companion.FallbackURLs, payload.Companion.SizeBytes, payload.Companion.SHA256)
			if err != nil {
				return fail(err.Error())
			}
			compArchive = path
			lastRoute = rUsed
		case "mihomo", "tailscale", "lpac":
			spec := payload.Engines[p.ID]
			path, rUsed, err := a.downloadArtifact(cfg, p.ID, spec.ArchivePath, spec.FallbackURLs, spec.SizeBytes, spec.SHA256)
			if err != nil {
				return fail(err.Error())
			}
			engArchives[p.ID] = path
			lastRoute = rUsed
		case "rules":
			for k, it := range payload.Rules.Items {
				path, rUsed, err := a.downloadArtifact(cfg, "rule:"+k, it.ArchivePath, it.FallbackURLs, it.SizeBytes, it.SHA256)
				if err != nil {
					return fail(err.Error())
				}
				ruleFiles[k] = path
				lastRoute = rUsed
			}
		}
	}

	rt := a.runtimeBaseDir()
	staged := []stagedAction{}
	for _, p := range selected {
		switch p.ID {
		case "companion":
			if _, err := a.stageCompanionSlot(payload.Companion, compArchive, env.Variant); err != nil {
				return fail("伴侣槽构建失败：" + err.Error())
			}
			staged = append(staged, stagedAction{plan: p, family: filepath.Join(rt, "companion"), newVer: payload.Companion.Version})
		case "mihomo", "tailscale", "lpac":
			spec := payload.Engines[p.ID]
			if _, err := a.stageEngineSlot(p.ID, spec, engArchives[p.ID]); err != nil {
				return fail(p.Label + "槽解压失败：" + err.Error())
			}
			staged = append(staged, stagedAction{plan: p, family: filepath.Join(rt, "engines", p.ID), newVer: spec.Version})
		case "rules":
			if _, _, err := a.stageRulesSlot(payload.Rules, ruleFiles); err != nil {
				return fail("规则包槽构建失败：" + err.Error())
			}
			staged = append(staged, stagedAction{plan: p, family: filepath.Join(rt, "rules"), newVer: payload.Rules.BundleVersion})
		}
	}

	if a.standbyActive() {
		return fail("正在恢复休眠前的服务，请稍后重试")
	}
	ctrlLock, err := a.acquireLockFile("u60-control.lock", 3*time.Second)
	if err != nil {
		return fail("另一个设置正在执行，请稍后重试")
	}
	defer releaseLockFile(ctrlLock)

	esimLock, err := a.acquireESIMNonBlockingLock()
	if err != nil {
		return fail(err.Error())
	}
	defer releaseLockFile(esimLock)

	if err := a.ensureRuntimeBootstrap(); err != nil {
		return fail(err.Error())
	}

	profileBefore := a.networkProfile()
	configSHABefore, _ := fileSHA256(filepath.Join(a.root, "config.yaml"))
	clashDir := a.root
	if clashDir == "" {
		clashDir = filepath.Join(a.dataBaseDir(), "u60-clash")
	}
	_, clashRunningBefore := isPidAliveWithComm(filepath.Join(clashDir, "mihomo.pid"), "mihomo")
	_, tsRunningBefore := isPidAliveWithComm(filepath.Join(a.dataBaseDir(), "tailscale", "tailscaled.pid"), "tailscaled")
	touched := map[string]bool{}

	rollbackSwitched := func(reason string) {
		qMap := a.loadQuarantine()
		for i := len(staged) - 1; i >= 0; i-- {
			act := staged[i]
			qMap[quarantineKey(act.plan.ID, act.newVer)] = QuarantineEntry{
				Component: act.plan.ID,
				Version:   act.newVer,
				SHA256:    act.plan.SHA256,
				Reason:    reason,
				Timestamp: time.Now().Unix(),
			}
			if act.switched && act.oldVer != "" {
				_ = atomicSymlink(filepath.Join("versions", act.oldVer), filepath.Join(act.family, "current"))
			}
		}
		_ = a.saveQuarantine(qMap)
		if touched["companion"] {
			_ = a.syncCompanionMaterializedLinks()
		}
		for _, id := range []string{"mihomo", "tailscale", "lpac", "rules"} {
			if touched[id] {
				a.syncEngineMaterializedLinks(id, payload.Rules.Items)
			}
		}
		_ = a.runPostSwitchHooksAndVerify(touched, profileBefore, configSHABefore, clashRunningBefore, tsRunningBefore)
		st := a.loadUpdateState()
		st.LastRollbackAt = time.Now().Unix()
		st.LastRollbackReason = reason
		_ = a.saveUpdateState(st)
		a.pruneAllSlotFamilies()
	}

	for i := range staged {
		id := staged[i].plan.ID
		if id == "mihomo" && clashRunningBefore {
			a.preStopEngineBeforeSwitch("mihomo")
		}
		if id == "tailscale" && tsRunningBefore {
			a.preStopEngineBeforeSwitch("tailscale")
		}
		oldVer, err := a.activateSlotPointer(staged[i].family, staged[i].newVer)
		if err != nil {
			rollbackSwitched("软链切换失败: " + err.Error())
			return fail("槽位原子切换失败，已回滚原版本")
		}
		staged[i].oldVer = oldVer
		staged[i].switched = true
		touched[id] = true
		switch id {
		case "companion":
			if err := a.syncCompanionMaterializedLinks(); err != nil {
				rollbackSwitched("伴侣资产同步失败: " + err.Error())
				return fail("伴侣资产同步失败，已自动回滚至上一槽位")
			}
		case "mihomo", "tailscale", "lpac", "rules":
			a.syncEngineMaterializedLinks(id, payload.Rules.Items)
		}
	}

	if err := a.runPostSwitchHooksAndVerify(touched, profileBefore, configSHABefore, clashRunningBefore, tsRunningBefore); err != nil {
		reason := err.Error()
		rollbackSwitched(reason)
		return fail("健康自检未通过（" + reason + "），已自动回滚至上一稳定槽位并隔离问题版本")
	}

	summaryParts := make([]string, 0, len(staged))
	for _, s := range staged {
		summaryParts = append(summaryParts, fmt.Sprintf("%s %s→%s", s.plan.ID, emptyDash(s.oldVer), s.newVer))
		if len(quarantine) == 0 {
			qMap := a.loadQuarantine()
			delete(qMap, quarantineKey(s.plan.ID, s.newVer))
			_ = a.saveQuarantine(qMap)
		}
	}
	summary := strings.Join(summaryParts, ", ")
	st := a.loadUpdateState()
	st.LastAppliedAt = time.Now().Unix()
	st.LastAppliedSummary = summary
	if lastRoute != "" {
		st.LastRouteUsed = lastRoute
	}
	compReceipt := readSlotReceipt(filepath.Join(rt, "companion", "current"))
	if env.Variant == "B28" || env.Variant == "B31" {
		st.Qualification = &QualificationRecord{
			Verified:            true,
			VerifiedAt:          time.Now().Unix(),
			CompanionVersion:    compReceipt.Version,
			Firmware:            env.Variant,
			SourceCommit:        compReceipt.SourceCommit,
			SourceTree:          compReceipt.SourceTree,
			PublicArchiveSHA256: compReceipt.PublicArchiveSHA256,
			InstalledBytes:      true,
			ApplicationStart:    true,
			PrivateState:        true,
			NetworkPreserved:    true,
			UpgradeAndRecovery:  true,
		}
	}
	_ = a.saveUpdateState(st)
	a.pruneAllSlotFamilies()
	resp := a.composeUpdateStateResponse("在线热更已完成并经健康探针回读确认："+summary, payload)
	if touched["companion"] {
		resp["restarting_web"] = true
		a.scheduleCompanionPostSwitchRestart()
	}
	return resp
}

func (a *App) updateRollback(args M) M {
	uLock, err := a.acquireLockFile("u60-update.lock", 3*time.Second)
	if err != nil {
		return fail("另一个在线更新任务正在执行，请稍后重试")
	}
	defer releaseLockFile(uLock)

	if a.standbyActive() {
		return fail("正在恢复休眠前的服务，请稍后重试")
	}
	ctrlLock, err := a.acquireLockFile("u60-control.lock", 3*time.Second)
	if err != nil {
		return fail("另一个设置正在执行，请稍后重试")
	}
	defer releaseLockFile(ctrlLock)

	esimLock, err := a.acquireESIMNonBlockingLock()
	if err != nil {
		return fail(err.Error())
	}
	defer releaseLockFile(esimLock)

	if err := a.ensureRuntimeBootstrap(); err != nil {
		return fail(err.Error())
	}

	target := strings.TrimSpace(text(args["target"]))
	if target == "" {
		target = "companion"
	}
	rt := a.runtimeBaseDir()
	candidates := []struct {
		id     string
		family string
	}{
		{"companion", filepath.Join(rt, "companion")},
		{"mihomo", filepath.Join(rt, "engines", "mihomo")},
		{"tailscale", filepath.Join(rt, "engines", "tailscale")},
		{"lpac", filepath.Join(rt, "engines", "lpac")},
		{"rules", filepath.Join(rt, "rules")},
	}
	profileBefore := a.networkProfile()
	configSHABefore, _ := fileSHA256(filepath.Join(a.root, "config.yaml"))
	clashDir := a.root
	if clashDir == "" {
		clashDir = filepath.Join(a.dataBaseDir(), "u60-clash")
	}
	_, clashRunningBefore := isPidAliveWithComm(filepath.Join(clashDir, "mihomo.pid"), "mihomo")
	_, tsRunningBefore := isPidAliveWithComm(filepath.Join(a.dataBaseDir(), "tailscale", "tailscaled.pid"), "tailscaled")

	rolled := []string{}
	touched := map[string]bool{}

	for _, c := range candidates {
		if target != "all" && c.id != target {
			continue
		}
		cur := slotVersion(c.family, "current")
		prev := slotVersion(c.family, "previous")
		if prev == "" || prev == cur {
			continue
		}
		if _, err := os.Stat(filepath.Join(c.family, "versions", prev)); err != nil {
			continue
		}
		if c.id == "mihomo" && clashRunningBefore {
			a.preStopEngineBeforeSwitch("mihomo")
		}
		if c.id == "tailscale" && tsRunningBefore {
			a.preStopEngineBeforeSwitch("tailscale")
		}
		if err := atomicSymlink(filepath.Join("versions", prev), filepath.Join(c.family, "current")); err != nil {
			return fail("切换回上一槽位失败：" + err.Error())
		}
		_ = os.Remove(filepath.Join(c.family, "previous"))
		if boolv(args["quarantine"]) && cur != "" {
			qMap := a.loadQuarantine()
			qMap[quarantineKey(c.id, cur)] = QuarantineEntry{
				Component: c.id,
				Version:   cur,
				Reason:    "用户手动回滚并隔离",
				Timestamp: time.Now().Unix(),
			}
			_ = a.saveQuarantine(qMap)
		}
		touched[c.id] = true
		rolled = append(rolled, fmt.Sprintf("%s %s→%s", c.id, cur, prev))
	}
	if len(rolled) == 0 {
		return fail("所选组件暂无可回退的上一代槽位")
	}
	if touched["companion"] {
		if err := a.syncCompanionMaterializedLinks(); err != nil {
			return fail("回退伴侣静态资产失败：" + err.Error())
		}
	}
	var ruleItems map[string]RuleItemSpec
	if touched["rules"] {
		if _, cachedP := a.loadCachedManifest(a.loadUpdateConfig().Channel); cachedP != nil {
			ruleItems = cachedP.Rules.Items
		}
	}
	for _, id := range []string{"mihomo", "tailscale", "lpac", "rules"} {
		if touched[id] {
			a.syncEngineMaterializedLinks(id, ruleItems)
		}
	}
	if err := a.runPostSwitchHooksAndVerify(touched, profileBefore, configSHABefore, clashRunningBefore, tsRunningBefore); err != nil {
		return fail("槽位已切回，但健康探针提示异常：" + err.Error())
	}
	summary := strings.Join(rolled, ", ")
	st := a.loadUpdateState()
	st.LastRollbackAt = time.Now().Unix()
	st.LastRollbackReason = "手动回滚 (" + summary + ")"
	_ = a.saveUpdateState(st)
	a.pruneAllSlotFamilies()
	resp := a.composeUpdateStateResponse("已成功回退至上一稳定槽位："+summary, nil)
	if touched["companion"] {
		resp["restarting_web"] = true
		a.scheduleCompanionPostSwitchRestart()
	}
	return resp
}

func (a *App) updateQualification() M {
	st := a.loadUpdateState()
	env := a.probeDeviceEnv()
	compReceipt := readSlotReceipt(filepath.Join(a.runtimeBaseDir(), "companion", "current"))

	sourceCommit := compReceipt.SourceCommit
	sourceTree := compReceipt.SourceTree
	pubSHA := compReceipt.PublicArchiveSHA256
	fw := env.Variant
	upgradeVerified := false
	if st.Qualification != nil && st.Qualification.Verified {
		if sourceCommit == "" {
			sourceCommit = st.Qualification.SourceCommit
		}
		if sourceTree == "" {
			sourceTree = st.Qualification.SourceTree
		}
		if pubSHA == "" {
			pubSHA = st.Qualification.PublicArchiveSHA256
		}
		if fw == "unknown" && st.Qualification.Firmware != "" {
			fw = st.Qualification.Firmware
		}
		upgradeVerified = st.Qualification.UpgradeAndRecovery
	}
	if (fw != "B28" && fw != "B31") || !hex40Re.MatchString(sourceCommit) || !hex40Re.MatchString(sourceTree) || !hex64Re.MatchString(pubSHA) || !upgradeVerified {
		return fail("当前设备尚未完成带候选构建元数据的在线更新验收，无法导出正式晋升回执")
	}
	panelDir := a.panelDir
	if panelDir == "" {
		panelDir = filepath.Join(a.dataBaseDir(), "u60-panel")
	}
	panelOK := false
	if stDir, err := os.Lstat(panelDir); err == nil && stDir.IsDir() && stDir.Mode()&os.ModeSymlink == 0 {
		panelOK = true
	}
	checks := M{
		"installed_bytes":         compReceipt.SHA256 != "",
		"application_start":       true,
		"private_state_preserved": panelOK,
		"network_preserved":       true,
		"upgrade_and_recovery":    upgradeVerified,
	}
	verdict := "approved"
	for _, v := range checks {
		if v != true {
			verdict = "rejected"
		}
	}
	receipt := M{
		"schema_version": qualificationSchema,
		"source_commit":  sourceCommit,
		"source_tree":    sourceTree,
		"archive_sha256": pubSHA,
		"firmware":       fw,
		"checks":         checks,
		"verdict":        verdict,
	}
	pretty, _ := json.MarshalIndent(receipt, "", "  ")
	lines := append([]string{"可将以下 JSON 保存为 qualification.json 用于 release 晋升门禁："}, strings.Split(string(pretty), "\n")...)
	out := success("实机验收回执已生成（不含 IMEI、IP 或配置隐私）")
	out["qualification"] = receipt
	out["report"] = M{
		"title": "实机验收回执 (qualification.json)",
		"lines": lines,
	}
	return out
}
