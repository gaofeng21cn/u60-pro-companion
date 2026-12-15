package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

const testRepoBase = "https://github.com/gaofeng21cn/u60-pro-companion"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func makeKeyPair(t *testing.T, keyID string) (PrivateSigningKeyFile, TrustRootsFile) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := PrivateSigningKeyFile{
		KeyID:      keyID,
		Algorithm:  "ed25519",
		PrivateKey: base64.StdEncoding.EncodeToString(priv),
		PublicKey:  base64.StdEncoding.EncodeToString(pub),
	}
	tr := TrustRootsFile{
		Schema: trustRootsSchema,
		Keys: []TrustKey{{
			KeyID:     keyID,
			Algorithm: "ed25519",
			PublicKey: p.PublicKey,
		}},
	}
	return p, tr
}

func makeTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var raw bytes.Buffer
	gz := gzip.NewWriter(&raw)
	tw := tar.NewWriter(gz)
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	var sums strings.Builder
	for _, k := range keys {
		if k != "SHA256SUMS" {
			sums.WriteString(sha(files[k]) + "  " + k + "\n")
		}
	}
	files["SHA256SUMS"] = []byte(sums.String())
	keys = append(keys, "SHA256SUMS")
	for _, name := range keys {
		data := files[name]
		hdr := &tar.Header{
			Name: name,
			Mode: 0755,
			Size: int64(len(data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

func makeGzipBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type updateTestRig struct {
	app      *App
	priv     PrivateSigningKeyFile
	roots    TrustRootsFile
	env      DeviceUpdateEnv
	dataDir  string
	stockDir string
	healthFn func(map[string]bool) error
}

func setupUpdateRig(t *testing.T) *updateTestRig {
	t.Helper()
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	tmpDir := filepath.Join(base, "tmp")
	stockDir := filepath.Join(tmpDir, "u60-stock-web")

	panelDir := filepath.Join(dataDir, "u60-panel")
	clashDir := filepath.Join(dataDir, "u60-clash")
	tsBinDir := filepath.Join(dataDir, "tailscale", "bin")
	webDir := filepath.Join(dataDir, "u60-web")
	for _, d := range []string{panelDir, filepath.Join(clashDir, "rules"), filepath.Join(clashDir, "ui"), tsBinDir, filepath.Join(webDir, "public"), stockDir} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(panelDir, "portable-release"), []byte("u60-pro-B28-20261001-000000\n"), 0600)
	_ = os.WriteFile(filepath.Join(panelDir, "network-profile"), []byte("clash\n"), 0600)
	_ = os.WriteFile(filepath.Join(panelDir, "portable-boot.sh"), []byte("#!/bin/sh\nexit 0\n"), 0700)
	for _, bin := range []string{"u60-panel", "panel-control", "panel-web", "panel-web-control", "u60-esim", "lpac"} {
		_ = os.WriteFile(filepath.Join(panelDir, bin), []byte("old-"+bin), 0700)
	}
	_ = os.WriteFile(filepath.Join(panelDir, "network-profile.sh"), []byte("#!/bin/sh\nexit 0\n"), 0700)
	_ = os.WriteFile(filepath.Join(clashDir, "config.yaml"), []byte("mixed-port: 7890\nsecret: keep-secret\n"), 0600)
	_ = os.WriteFile(filepath.Join(clashDir, "mihomo"), []byte("old-mihomo"), 0700)
	_ = os.WriteFile(filepath.Join(clashDir, "rules", "cn-domain.mrs"), []byte("old-rule"), 0600)
	_ = os.WriteFile(filepath.Join(tsBinDir, "tailscale"), []byte("old-ts"), 0700)
	_ = os.WriteFile(filepath.Join(tsBinDir, "tailscaled"), []byte("old-tsd"), 0700)

	stockIndex := []byte("<html><head></head><body><ul class=\"main-navigation-list\"><li class=\"stock\"><ul class=\"nested\"><li>1</li></ul></li></ul><script data-main=\"js/main\"></script></body></html>")
	stockMain := []byte("require.config({paths:{app:'js/app'}});")
	stockMenu := []byte("define(function(){return[{hash:'#home'}];});")
	for rel, content := range map[string][]byte{
		"index.html":                   stockIndex,
		"js/main.js":                   stockMain,
		"js/config/ufi/U60Pro/menu.js": stockMenu,
	} {
		dst := filepath.Join(stockDir, rel)
		_ = os.MkdirAll(filepath.Dir(dst), 0755)
		_ = os.WriteFile(dst, content, 0644)
	}
	factorySums := fmt.Sprintf("%s  index.html\n%s  js/main.js\n%s  js/config/ufi/U60Pro/menu.js\n",
		sha(stockIndex), sha(stockMain), sha(stockMenu))
	_ = os.WriteFile(filepath.Join(webDir, "factory-web.sha256"), []byte(factorySums), 0644)

	priv, roots := makeKeyPair(t, defaultTrustRootKeyID)
	rig := &updateTestRig{
		priv:     priv,
		roots:    roots,
		dataDir:  dataDir,
		stockDir: stockDir,
		env: DeviceUpdateEnv{
			Variant:         "B28",
			FirmwareVersion: "BD_FLYMODEMMU5250V1.0.0B28",
			Kernel:          "5.15.185-perf",
			BootABI:         1,
			LinkType:        "wifi_or_wan",
			Metered:         false,
			FreeBytes:       256 * 1024 * 1024,
		},
	}
	app := &App{
		root:           clashDir,
		panelDir:       panelDir,
		dataRoot:       dataDir,
		tmpRoot:        tmpDir,
		stockWebDir:    stockDir,
		testTrustRoots: &rig.roots,
		testDeviceEnv:  func() DeviceUpdateEnv { return rig.env },
		testHealthVerify: func(touched map[string]bool) error {
			if rig.healthFn != nil {
				return rig.healthFn(touched)
			}
			return nil
		},
		testAPI: func(method, path string, _ any) (M, error) {
			if method == "GET" && path == "/configs" {
				return M{"mode": "rule"}, nil
			}
			return M{}, nil
		},
	}
	rig.app = app
	return rig
}

func buildSignedTestManifest(t *testing.T, priv PrivateSigningKeyFile, compBytes, mihomoGz, ruleBytes []byte) []byte {
	t.Helper()
	payload := M{
		"schema":       channelManifestSchema,
		"channel":      "canary",
		"snapshot_id":  "20261205T080000Z-canary",
		"published_at": "2026-12-05T08:00:00Z",
		"min_boot_abi": 1,
		"supported_firmwares": M{
			"B28": M{"firmware_version": "BD_FLYMODEMMU5250V1.0.0B28", "kernel": "5.15.185-perf"},
			"B31": M{"firmware_version": "BD_CNMU5250V1.0.0B31", "kernel": "5.15.194-perf"},
		},
		"boot_shim": M{
			"abi":              1,
			"boot_fingerprint": "sha256:" + strings.Repeat("a", 64),
		},
		"companion": M{
			"version":               "0.3.0",
			"release_tag":           "v0.3.0-companion",
			"min_boot_abi":          1,
			"archive_path":          "/u60/companion/0.3.0/companion-slot.tar.gz",
			"fallback_urls":         []string{testRepoBase + "/companion-0.3.0.tar.gz"},
			"size_bytes":            len(compBytes),
			"sha256":                sha(compBytes),
			"source_commit":         strings.Repeat("b", 40),
			"source_tree":           strings.Repeat("c", 40),
			"public_archive_sha256": strings.Repeat("d", 64),
			"notes":                 "引擎级热更验证版",
		},
		"engines": M{
			"mihomo": M{
				"version":       "1.19.32",
				"format":        "gzip",
				"binaries":      []string{"mihomo"},
				"archive_path":  "/u60/engines/mihomo-1.19.32.gz",
				"fallback_urls": []string{testRepoBase + "/mihomo-1.19.32.gz"},
				"size_bytes":    len(mihomoGz),
				"sha256":        sha(mihomoGz),
			},
		},
		"rules": M{
			"bundle_version": "20261205",
			"items": M{
				"cn-domain": M{
					"file_name":     "cn-domain.mrs",
					"provider_name": "cn-domain",
					"archive_path":  "/u60/rules/20261205/cn-domain.mrs",
					"fallback_urls": []string{testRepoBase + "/cn-domain.mrs"},
					"size_bytes":    len(ruleBytes),
					"sha256":        sha(ruleBytes),
				},
			},
		},
	}
	raw, _ := json.Marshal(payload)
	signed, err := signManifestPayload(raw, priv)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestCanonicalJSONAndEd25519TamperRejection(t *testing.T) {
	c1, err := canonicalJSONBytes([]byte(`{"b":2,"a":{"y":"<ok>","x":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	c2, err := canonicalJSONBytes([]byte(`{ "a" : { "x" : 1 , "y" : "<ok>" } , "b" : 2 }`))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c1, c2) || string(c1) != `{"a":{"x":1,"y":"<ok>"},"b":2}` {
		t.Fatalf("unexpected canonical JSON: %s", string(c1))
	}

	priv, roots := makeKeyPair(t, "test-key-1")
	comp := []byte("comp")
	mh := makeGzipBytes(t, []byte("mh"))
	rule := []byte("rule")
	signed := buildSignedTestManifest(t, priv, comp, mh, rule)

	if _, _, err := verifySignedManifest(signed, roots); err != nil {
		t.Fatalf("expected valid signature, got: %v", err)
	}

	tampered := bytes.Replace(signed, []byte(`"0.3.0"`), []byte(`"0.3.1"`), 1)
	if _, _, err := verifySignedManifest(tampered, roots); err == nil {
		t.Fatal("expected tampered manifest to fail verification")
	}

	revokedRoots := TrustRootsFile{
		Schema: trustRootsSchema,
		Keys: []TrustKey{{
			KeyID:     "test-key-1",
			Algorithm: "ed25519",
			PublicKey: priv.PublicKey,
			Revoked:   true,
		}},
	}
	if _, _, err := verifySignedManifest(signed, revokedRoots); err == nil {
		t.Fatal("expected revoked key to be rejected")
	}
}

func TestFlatInstallBootstrapPreservesRealPanelDir(t *testing.T) {
	rig := setupUpdateRig(t)
	if err := rig.app.ensureRuntimeBootstrap(); err != nil {
		t.Fatal(err)
	}
	panelInfo, err := os.Lstat(rig.app.panelDir)
	if err != nil || !panelInfo.IsDir() || panelInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatal("/data/u60-panel must remain a real directory, not a symlink")
	}
	binInfo, err := os.Lstat(filepath.Join(rig.app.panelDir, "u60-panel"))
	if err != nil || binInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected u60-panel binary inside /data/u60-panel to become an indirect symlink")
	}
	gotBytes, err := os.ReadFile(filepath.Join(rig.app.panelDir, "u60-panel"))
	if err != nil || string(gotBytes) != "old-u60-panel" {
		t.Fatalf("expected seeded binary content, got %q (%v)", string(gotBytes), err)
	}
}

func TestMultiRouteFailoverETagAndRangeResume(t *testing.T) {
	rig := setupUpdateRig(t)
	_ = rig.app.saveUpdateConfig(UpdateConfig{
		Channel:    "canary",
		Policy:     "smart",
		MirrorBase: testRepoBase,
	})

	compArchive := makeTarGz(t, map[string][]byte{
		"bin/u60-panel":                    []byte("new-u60-panel"),
		"bin/panel-control":                []byte("new-panel-control"),
		"bin/panel-web":                    []byte("new-panel-web"),
		"bin/panel-web-control":            []byte("new-panel-web-control"),
		"web-extension/js/u60-enhanced.js": []byte("define([],function(){});"),
	})
	mhGz := makeGzipBytes(t, []byte("new-mihomo-1.19.32-binary-payload"))
	ruleData := []byte("new-cn-domain-mrs-content-0123456789")
	signedManifest := buildSignedTestManifest(t, rig.priv, compArchive, mhGz, ruleData)

	proxyHits := 0
	rangeHits := 0

	rig.app.updateDirectHTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/manifest.json") {
				if req.Header.Get("If-None-Match") == `"etag-v1"` {
					return &http.Response{StatusCode: http.StatusNotModified, Body: io.NopCloser(bytes.NewReader(nil)), Header: http.Header{}}, nil
				}
				h := http.Header{}
				h.Set("ETag", `"etag-v1"`)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(signedManifest)), Header: h}, nil
			}
			return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(bytes.NewReader(nil)), Header: http.Header{}}, nil
		}),
	}

	cacheDir := filepath.Join(rig.app.runtimeBaseDir(), "cache")
	_ = os.MkdirAll(cacheDir, 0700)
	partialPath := filepath.Join(cacheDir, sha(ruleData)+".blob.part")
	_ = os.WriteFile(partialPath, ruleData[:10], 0600)

	rig.app.updateProxyHTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			proxyHits++
			switch {
			case strings.Contains(req.URL.Path, "companion-0.3.0"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(compArchive)), Header: http.Header{}}, nil
			case strings.Contains(req.URL.Path, "mihomo-1.19.32"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(mhGz)), Header: http.Header{}}, nil
			case strings.Contains(req.URL.Path, "cn-domain.mrs"):
				rng := req.Header.Get("Range")
				if strings.HasPrefix(rng, "bytes=") {
					rangeHits++
					off, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-"))
					h := http.Header{}
					h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, len(ruleData)-1, len(ruleData)))
					return &http.Response{StatusCode: http.StatusPartialContent, Body: io.NopCloser(bytes.NewReader(ruleData[off:])), Header: h}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(ruleData)), Header: http.Header{}}, nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewReader(nil)), Header: http.Header{}}, nil
		}),
	}

	chk1 := rig.app.dispatch(Request{Action: "web.update.check", Args: M{}})
	if !boolv(chk1["ok"]) || number(chk1["available_count"]) != 3 {
		t.Fatalf("expected 3 available updates, got: %v", chk1)
	}
	chk2 := rig.app.dispatch(Request{Action: "web.update.check", Args: M{}})
	if !boolv(chk2["ok"]) || !strings.Contains(text(chk2["message"]), "304") {
		t.Fatalf("expected ETag 304 message, got: %v", chk2)
	}

	applied := rig.app.dispatch(Request{Action: "web.update.apply", Args: M{"target": "all"}})
	if !boolv(applied["ok"]) {
		t.Fatalf("apply failed: %v", applied)
	}
	if proxyHits == 0 || rangeHits != 1 {
		t.Fatalf("expected proxy fallback and 1 Range 206 resume, got proxyHits=%d rangeHits=%d", proxyHits, rangeHits)
	}

	patchedMain, err := os.ReadFile(filepath.Join(rig.dataDir, "u60-web", "public", "js", "main.js"))
	if err != nil || !strings.Contains(string(patchedMain), `urlArgs:"u60=0.3.0"`) {
		t.Fatalf("expected synthesized main.js with u60=0.3.0 cache tag, got %q (%v)", string(patchedMain), err)
	}
	newMihomo, _ := os.ReadFile(filepath.Join(rig.app.root, "mihomo"))
	if string(newMihomo) != "new-mihomo-1.19.32-binary-payload" {
		t.Fatalf("unexpected mihomo payload: %q", string(newMihomo))
	}

	qualResp := rig.app.dispatch(Request{Action: "web.update.qualification", Args: M{}})
	if !boolv(qualResp["ok"]) {
		t.Fatalf("qualification failed: %v", qualResp)
	}
	qObj := obj(qualResp["qualification"])
	if text(qObj["verdict"]) != "approved" || text(qObj["firmware"]) != "B28" || text(qObj["schema_version"]) != qualificationSchema {
		t.Fatalf("unexpected qualification receipt: %v", qObj)
	}

	// Verify manual rollback to previous slot
	rbResp := rig.app.dispatch(Request{Action: "web.update.rollback", Args: M{"target": "companion"}})
	if !boolv(rbResp["ok"]) {
		t.Fatalf("manual rollback failed: %v", rbResp)
	}
	restoredPanel, _ := os.ReadFile(filepath.Join(rig.app.panelDir, "u60-panel"))
	if string(restoredPanel) != "old-u60-panel" {
		t.Fatalf("expected restored old-u60-panel after manual rollback, got %q", string(restoredPanel))
	}
}

func TestCellularMeteredGuardAndESIMLockProtection(t *testing.T) {
	rig := setupUpdateRig(t)
	rig.env.LinkType = "cellular"
	rig.env.Metered = true
	_ = rig.app.saveUpdateConfig(UpdateConfig{
		Channel:    "canary",
		Policy:     "smart",
		MirrorBase: testRepoBase,
	})

	compArchive := makeTarGz(t, map[string][]byte{
		"bin/u60-panel":         []byte("v2-panel"),
		"bin/panel-control":     []byte("v2-control"),
		"bin/panel-web":         []byte("v2-web"),
		"bin/panel-web-control": []byte("v2-web-control"),
	})
	mhGz := makeGzipBytes(t, []byte("v2-mihomo"))
	ruleData := []byte("v2-rule")
	signed := buildSignedTestManifest(t, rig.priv, compArchive, mhGz, ruleData)

	rig.app.updateDirectHTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/manifest.json"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(signed)), Header: http.Header{}}, nil
			case strings.Contains(req.URL.Path, "companion-slot"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(compArchive)), Header: http.Header{}}, nil
			case strings.Contains(req.URL.Path, "mihomo"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(mhGz)), Header: http.Header{}}, nil
			case strings.Contains(req.URL.Path, "cn-domain"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(ruleData)), Header: http.Header{}}, nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewReader(nil)), Header: http.Header{}}, nil
		}),
	}

	blocked := rig.app.dispatch(Request{Action: "update.apply", Args: M{"target": "all"}})
	if boolv(blocked["ok"]) || !boolv(blocked["need_confirm_metered"]) {
		t.Fatalf("expected metered confirmation prompt for L3 engine on cellular, got: %v", blocked)
	}

	tickRes := rig.app.dispatch(Request{Action: "web.update.tick", Args: M{}})
	if !boolv(tickRes["ok"]) {
		t.Fatalf("smart tick failed: %v", tickRes)
	}
	if got := slotVersion(filepath.Join(rig.app.runtimeBaseDir(), "companion"), "current"); got != "0.3.0" {
		t.Fatalf("expected smart tick to update L2 companion to 0.3.0, got %q", got)
	}
	if got := slotVersion(filepath.Join(rig.app.runtimeBaseDir(), "engines", "mihomo"), "current"); got != "baseline" {
		t.Fatalf("expected smart tick on cellular to defer L3 mihomo, got %q", got)
	}

	esimDir := filepath.Join(rig.app.tempBaseDir(), "u60-esim")
	_ = os.MkdirAll(esimDir, 0700)
	lockF, err := os.OpenFile(filepath.Join(esimDir, "job.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer lockF.Close()
	if err := syscall.Flock(int(lockF.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(lockF.Fd()), syscall.LOCK_UN)

	esimBlocked := rig.app.dispatch(Request{Action: "update.apply", Args: M{"target": "mihomo", "confirm_metered": true}})
	if boolv(esimBlocked["ok"]) || !strings.Contains(text(esimBlocked["message"]), "eSIM") {
		t.Fatalf("expected active eSIM lock to block apply, got: %v", esimBlocked)
	}
}

func TestHealthCheckFailureAutoRollbacksAndQuarantines(t *testing.T) {
	rig := setupUpdateRig(t)
	_ = rig.app.saveUpdateConfig(UpdateConfig{
		Channel:    "canary",
		Policy:     "smart",
		MirrorBase: testRepoBase,
	})
	compArchive := makeTarGz(t, map[string][]byte{
		"bin/u60-panel":         []byte("broken-panel"),
		"bin/panel-control":     []byte("broken-control"),
		"bin/panel-web":         []byte("broken-web"),
		"bin/panel-web-control": []byte("broken-web-control"),
	})
	mhGz := makeGzipBytes(t, []byte("ok-mihomo"))
	ruleData := []byte("ok-rule")
	signed := buildSignedTestManifest(t, rig.priv, compArchive, mhGz, ruleData)

	rig.app.updateDirectHTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/manifest.json") {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(signed)), Header: http.Header{}}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(compArchive)), Header: http.Header{}}, nil
		}),
	}

	failProbe := true
	rig.healthFn = func(_ map[string]bool) error {
		if failProbe {
			failProbe = false
			return fmt.Errorf("模拟新版本崩溃")
		}
		return nil
	}

	res := rig.app.dispatch(Request{Action: "update.apply", Args: M{"target": "companion"}})
	if boolv(res["ok"]) || !strings.Contains(text(res["message"]), "自动回滚") {
		t.Fatalf("expected auto-rollback message, got: %v", res)
	}
	curVer := slotVersion(filepath.Join(rig.app.runtimeBaseDir(), "companion"), "current")
	if curVer == "0.3.0" {
		t.Fatalf("expected companion current to roll back from 0.3.0, still %q", curVer)
	}
	gotPanel, _ := os.ReadFile(filepath.Join(rig.app.panelDir, "u60-panel"))
	if string(gotPanel) != "old-u60-panel" {
		t.Fatalf("expected previous binary bytes restored, got %q", string(gotPanel))
	}
	qMap := rig.app.loadQuarantine()
	if _, exists := qMap["companion@0.3.0"]; !exists {
		t.Fatalf("expected companion@0.3.0 to be quarantined, got %v", qMap)
	}
}

func TestForwardCompatibilityReadonlyStateAndMetadataIsolation(t *testing.T) {
	rig := setupUpdateRig(t)

	// 1. Readonly update.state must never create /data/u60-runtime.
	stResp := rig.app.dispatch(Request{Action: "web.update.state", Args: M{}})
	if !boolv(stResp["ok"]) {
		t.Fatalf("update.state failed: %v", stResp)
	}
	if _, err := os.Stat(rig.app.runtimeBaseDir()); !os.IsNotExist(err) {
		t.Fatalf("expected readonly update.state not to create runtime dir, stat err=%v", err)
	}

	// 2. Background tick without configured mirror/manifest must stay silent (no error).
	tickSilent := rig.app.dispatch(Request{Action: "web.update.tick", Args: M{}})
	if !boolv(tickSilent["ok"]) {
		t.Fatalf("expected unconfigured background tick to be silent ok, got: %v", tickSilent)
	}
	if st := rig.app.loadUpdateState(); st.LastCheckError != "" {
		t.Fatalf("expected empty last_check_error on silent tick, got %q", st.LastCheckError)
	}

	// 3. Unknown future fields inside signed manifest & payload remain accepted.
	compArchive := makeTarGz(t, map[string][]byte{
		"bin/u60-panel":                   []byte("v3-panel"),
		"bin/panel-control":               []byte("v3-control"),
		"bin/panel-web":                   []byte("v3-web"),
		"bin/panel-web-control":           []byte("v3-web-control"),
		"web-extension/js/u60-enhanced.js": []byte("// v3"),
		"web-extension/update-trust-roots.json": []byte(`{"should":"not-leak"}`),
		"meta/update-trust-roots.json":    mustJSON(rig.roots),
		"meta/factory-web.sha256":         []byte("fake-meta-ignored-when-existing"),
		"clash-ui/ui/index.html":          []byte("<html>clash-v3</html>"),
		"clash-ui/config.example.yaml":    []byte("port: 7891\n"),
	})
	mhGz := makeGzipBytes(t, []byte("v3-mihomo"))
	ruleData := []byte("v3-rule")
	baseSigned := buildSignedTestManifest(t, rig.priv, compArchive, mhGz, ruleData)
	var envMap map[string]any
	if err := json.Unmarshal(baseSigned, &envMap); err != nil {
		t.Fatal(err)
	}
	payMap := envMap["payload"].(map[string]any)
	payMap["future_flag"] = true
	payMap["future_meta"] = map[string]any{"nested": 42}
	rawPay, _ := json.Marshal(payMap)
	resigned, err := signManifestPayload(rawPay, rig.priv)
	if err != nil {
		t.Fatal(err)
	}
	var resSignedMap map[string]any
	_ = json.Unmarshal(resigned, &resSignedMap)
	resSignedMap["future_envelope_note"] = "forward-compat"
	forwardSigned, _ := json.Marshal(resSignedMap)

	_ = rig.app.saveUpdateConfig(UpdateConfig{
		Channel:    "canary",
		Policy:     "smart",
		MirrorBase: testRepoBase,
	})
	rig.app.updateDirectHTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/manifest.json") {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(forwardSigned)), Header: http.Header{}}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(compArchive)), Header: http.Header{}}, nil
		}),
	}
	// Restore clean meta hash file inside archive so loadFactoryWebHashes picks valid B28 hashes.
	compArchiveClean := makeTarGz(t, map[string][]byte{
		"bin/u60-panel":                         []byte("v3-panel"),
		"bin/panel-control":                     []byte("v3-control"),
		"bin/panel-web":                         []byte("v3-web"),
		"bin/panel-web-control":                 []byte("v3-web-control"),
		"web-extension/js/u60-enhanced.js":      []byte("// v3"),
		"web-extension/update-trust-roots.json": []byte(`{"should":"not-leak"}`),
		"meta/update-trust-roots.json":          mustJSON(rig.roots),
		"meta/factory-web.sha256":               func() []byte { b, _ := os.ReadFile(filepath.Join(rig.dataDir, "u60-web", "factory-web.sha256")); return b }(),
		"clash-ui/ui/index.html":                []byte("<html>clash-v3</html>"),
		"clash-ui/config.example.yaml":          []byte("port: 7891\n"),
	})
	payMap["companion"].(map[string]any)["size_bytes"] = len(compArchiveClean)
	payMap["companion"].(map[string]any)["sha256"] = sha(compArchiveClean)
	rawPay2, _ := json.Marshal(payMap)
	resigned2, _ := signManifestPayload(rawPay2, rig.priv)
	_ = json.Unmarshal(resigned2, &resSignedMap)
	resSignedMap["future_envelope_note"] = "forward-compat"
	forwardSigned2, _ := json.Marshal(resSignedMap)

	rig.app.updateDirectHTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/manifest.json") {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(forwardSigned2)), Header: http.Header{}}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(compArchiveClean)), Header: http.Header{}}, nil
		}),
	}

	ap := rig.app.dispatch(Request{Action: "web.update.apply", Args: M{"target": "companion"}})
	if !boolv(ap["ok"]) {
		t.Fatalf("apply with forward-compat fields failed: %v", ap)
	}
	// Verify meta files did NOT leak into public web dir, while u60-web/ and clash-ui/ were updated.
	if _, err := os.Stat(filepath.Join(rig.dataDir, "u60-web", "public", "update-trust-roots.json")); !os.IsNotExist(err) {
		t.Fatal("metadata update-trust-roots.json leaked into public web dir")
	}
	if _, err := os.Stat(filepath.Join(rig.dataDir, "u60-web", "update-trust-roots.json")); err != nil {
		t.Fatalf("expected u60-web/update-trust-roots.json updated: %v", err)
	}
	uiBytes, err := os.ReadFile(filepath.Join(rig.app.root, "ui", "index.html"))
	if err != nil || string(uiBytes) != "<html>clash-v3</html>" {
		t.Fatalf("expected clash-ui updated, got %q (%v)", string(uiBytes), err)
	}
	// Verify downloaded .blob files were cleaned up after apply.
	if entries, err := os.ReadDir(filepath.Join(rig.app.runtimeBaseDir(), "cache")); err == nil {
		for _, ent := range entries {
			if strings.HasSuffix(ent.Name(), ".blob") {
				t.Fatalf("expected cache blob %s to be pruned", ent.Name())
			}
		}
	}
}

func TestRangeMismatchResetsPartFile(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "bad.blob.part")
	_ = os.WriteFile(part, []byte("0123456789"), 0600)
	rc := routeCandidate{
		route:  "edge_mirror",
		target: testRepoBase + "/bad.bin",
		client: &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				h := http.Header{}
				h.Set("Content-Range", "bytes 0-99/100")
				return &http.Response{StatusCode: http.StatusPartialContent, Body: io.NopCloser(bytes.NewReader(make([]byte, 90))), Header: h}, nil
			}),
		},
	}
	err := downloadFromRoute(rc, part, 100)
	if err == nil || !strings.Contains(err.Error(), "Content-Range") {
		t.Fatalf("expected Content-Range mismatch error, got %v", err)
	}
	if _, stErr := os.Stat(part); !os.IsNotExist(stErr) {
		t.Fatal("expected mismatched .part file to be removed")
	}
}

func TestDefaultMirrorPresetClearSnapshotAndRestartFlag(t *testing.T) {
	rig := setupUpdateRig(t)

	// 1. State response always advertises default_mirror_base without creating u60-runtime.
	st0 := rig.app.dispatch(Request{Action: "web.update.state", Args: M{}})
	if text(st0["default_mirror_base"]) != defaultEdgeMirrorBase {
		t.Fatalf("expected default_mirror_base %q, got %v", defaultEdgeMirrorBase, st0["default_mirror_base"])
	}
	if _, err := os.Stat(rig.app.runtimeBaseDir()); !os.IsNotExist(err) {
		t.Fatalf("expected runtime dir not created on readonly state")
	}

	// 2. Setting mirror_base="default" resolves to defaultEdgeMirrorBase, and clearing sets MirrorExplicit.
	cfgDef := rig.app.dispatch(Request{Action: "web.update.config", Args: M{"mirror_base": "default"}})
	if !boolv(cfgDef["ok"]) || text(cfgDef["mirror_base"]) != defaultEdgeMirrorBase {
		t.Fatalf("expected default mirror applied, got: %v", cfgDef)
	}
	// When runtime/state dir exists (written by saveUpdateConfig), screen-snapshot.json is populated automatically.
	snapPath := filepath.Join(rig.app.runtimeBaseDir(), "state", "screen-snapshot.json")
	if _, err := os.Stat(snapPath); err != nil {
		t.Fatalf("expected screen-snapshot.json refreshed when state dir exists: %v", err)
	}
	cfgClr := rig.app.dispatch(Request{Action: "web.update.config", Args: M{"mirror_base": ""}})
	if !boolv(cfgClr["ok"]) || text(cfgClr["mirror_base"]) != "" {
		t.Fatalf("expected mirror cleared, got: %v", cfgClr)
	}
	if loaded := rig.app.loadUpdateConfig(); !loaded.MirrorExplicit || loaded.MirrorBase != "" {
		t.Fatalf("expected MirrorExplicit=true and empty MirrorBase, got %+v", loaded)
	}

	// 3. Companion hot-apply response reports restarting_web=true.
	compArchive := makeTarGz(t, map[string][]byte{
		"bin/u60-panel":                   []byte("v2-panel"),
		"bin/panel-control":               []byte("v2-control"),
		"bin/panel-web":                   []byte("v2-web"),
		"bin/panel-web-control":           []byte("v2-web-control"),
		"web-extension/js/u60-enhanced.js": []byte("// v2"),
		"meta/update-trust-roots.json":    mustJSON(rig.roots),
		"clash-ui/ui/index.html":          []byte("<html>clash</html>"),
		"clash-ui/config.example.yaml":    []byte("port: 7890\n"),
	})
	signed := buildSignedTestManifest(t, rig.priv, compArchive, makeGzipBytes(t, []byte("mh")), []byte("rule"))
	rig.app.updateDirectHTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "manifest.json") {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(signed)), Header: http.Header{}}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(compArchive)), Header: http.Header{}}, nil
		}),
	}
	_ = rig.app.dispatch(Request{Action: "web.update.config", Args: M{"channel": "canary", "mirror_base": testRepoBase}})
	ap := rig.app.dispatch(Request{Action: "web.update.apply", Args: M{"target": "companion"}})
	if !boolv(ap["ok"]) || !boolv(ap["restarting_web"]) {
		t.Fatalf("expected restarting_web=true on companion apply, got: %v", ap)
	}
}

func TestPatchWebAssetHomeDualSimAndOptionalManifest(t *testing.T) {
	stockHome := []byte(`if(` + homeDualSimOld + `{}`)
	patched, err := patchWebAsset("js/auth/home.js", stockHome, sha(stockHome), "0.3.2")
	if err != nil {
		t.Fatalf("patchWebAsset(js/auth/home.js) failed: %v", err)
	}
	if !strings.Contains(string(patched), "sim2_states") || strings.Contains(string(patched), "location.reload") {
		t.Fatalf("unexpected patched home.js output: %s", patched)
	}
	if _, err := patchWebAsset("js/auth/home.js", patched, sha(stockHome), "0.3.2"); err == nil {
		t.Fatal("expected re-patching already patched home.js to fail")
	}

	tmp := t.TempDir()
	app := &App{dataRoot: filepath.Join(tmp, "data")}
	webDir := filepath.Join(app.dataBaseDir(), "u60-web")
	_ = os.MkdirAll(webDir, 0755)
	h3 := strings.Repeat("a", 64)
	_ = os.WriteFile(filepath.Join(webDir, "factory-web-B31.sha256"), []byte(
		h3+"  index.html\n"+h3+"  js/main.js\n"+h3+"  js/config/ufi/U60Pro/menu.js\n"+sha(stockHome)+"  js/auth/home.js\n",
	), 0644)
	got, err := app.loadFactoryWebHashes("B31", filepath.Join(tmp, "none"))
	if err != nil {
		t.Fatalf("expected 4-entry B31 manifest to load, got: %v", err)
	}
	if got["js/auth/home.js"] != sha(stockHome) || len(got) != 4 {
		t.Fatalf("unexpected manifest entries: %v", got)
	}
	_ = os.WriteFile(filepath.Join(webDir, "factory-web-B31.sha256"), []byte(
		h3+"  index.html\n"+h3+"  js/main.js\n"+h3+"  js/config/ufi/U60Pro/menu.js\n"+h3+"  js/unknown.js\n",
	), 0644)
	if _, err := app.loadFactoryWebHashes("B31", filepath.Join(tmp, "none")); err == nil {
		t.Fatal("expected unknown stock asset entry to be rejected")
	}
}

func TestReconcileCurrentCompanionWebAssetsHealsMissingHomeJS(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	tmpDir := filepath.Join(base, "tmp")
	stockDir := filepath.Join(tmpDir, "u60-stock-web")
	compSlot := filepath.Join(dataDir, "u60-runtime", "companion", "versions", "0.3.4")
	webDir := filepath.Join(dataDir, "u60-web")
	webPubLive := filepath.Join(webDir, "public")
	webPubSlot := filepath.Join(compSlot, "web-public")
	metaDir := filepath.Join(compSlot, "meta")

	for _, d := range []string{stockDir, metaDir, webPubSlot, webPubLive} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}

	stockIndex := []byte("<html><head></head><body><ul class=\"main-navigation-list\"><li class=\"stock\"><ul class=\"nested\"><li>1</li></ul></li></ul><script data-main=\"js/main\"></script></body></html>")
	stockMain := []byte("require.config({paths:{app:'js/app'}});")
	stockMenu := []byte("define(function(){return[{hash:'#home'}];});")
	stockHome := []byte(`if(` + homeDualSimOld + `{}`)
	stockFiles := map[string][]byte{
		"index.html":                   stockIndex,
		"js/main.js":                   stockMain,
		"js/config/ufi/U60Pro/menu.js": stockMenu,
		"js/auth/home.js":              stockHome,
	}
	for rel, raw := range stockFiles {
		p := filepath.Join(stockDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0644); err != nil {
			t.Fatal(err)
		}
	}

	manifest := fmt.Sprintf("%s  index.html\n%s  js/main.js\n%s  js/config/ufi/U60Pro/menu.js\n%s  js/auth/home.js\n",
		sha(stockIndex), sha(stockMain), sha(stockMenu), sha(stockHome))
	if err := os.WriteFile(filepath.Join(metaDir, "factory-web-B31.sha256"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	// Simulate an older 3-asset factory.sha256 left behind before self-heal.
	legacySums := fmt.Sprintf("%s  index.html\n%s  js/main.js\n%s  js/config/ufi/U60Pro/menu.js\n",
		sha(stockIndex), sha(stockMain), sha(stockMenu))
	if err := os.WriteFile(filepath.Join(webDir, "factory.sha256"), []byte(legacySums), 0600); err != nil {
		t.Fatal(err)
	}
	if err := atomicSymlink(filepath.Join("versions", "0.3.4"), filepath.Join(dataDir, "u60-runtime", "companion", "current")); err != nil {
		t.Fatal(err)
	}

	// Simulate an older companion binary staging 0.3.4 with only the 3 legacy stock files.
	for _, rel := range stockWebAssets {
		patched, err := patchWebAsset(rel, stockFiles[rel], sha(stockFiles[rel]), "0.3.4")
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{webPubSlot, webPubLive} {
			dst := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dst, patched, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}

	app := &App{
		dataRoot:    dataDir,
		tmpRoot:     tmpDir,
		root:        filepath.Join(dataDir, "u60-clash"),
		panelDir:    filepath.Join(dataDir, "u60-panel"),
		stockWebDir: stockDir,
		testDeviceEnv: func() DeviceUpdateEnv {
			return DeviceUpdateEnv{Variant: "B31", FirmwareVersion: "BD_CNMU5250V1.0.0B31"}
		},
	}

	changed, err := app.reconcileCurrentCompanionWebAssets("")
	if err != nil || !changed {
		t.Fatalf("expected reconcileCurrentCompanionWebAssets to heal missing home.js (changed=%v, err=%v)", changed, err)
	}

	for _, p := range []string{
		filepath.Join(webPubSlot, "js", "auth", "home.js"),
		filepath.Join(webPubLive, "js", "auth", "home.js"),
	} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("expected %s to exist after reconcile: %v", p, err)
		}
		if st.Mode().Perm() != 0644 {
			t.Fatalf("expected 0644 on %s, got %o", p, st.Mode().Perm())
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "sim2_states") || strings.Contains(string(b), "location.reload") {
			t.Fatalf("unexpected reconciled content in %s: %s", p, b)
		}
	}
	sumsAfter, err := os.ReadFile(filepath.Join(webDir, "factory.sha256"))
	if err != nil || !strings.Contains(string(sumsAfter), "js/auth/home.js") {
		t.Fatalf("expected factory.sha256 to include js/auth/home.js, got: %s (err=%v)", sumsAfter, err)
	}

	changedAgain, err := app.reconcileCurrentCompanionWebAssets("")
	if err != nil || changedAgain {
		t.Fatalf("expected idempotent second reconcile (changed=%v, err=%v)", changedAgain, err)
	}

	// Corrupt stock js/auth/home.js in an isolated temp root and ensure reconcile fails closed.
	badBase := t.TempDir()
	badData := filepath.Join(badBase, "data")
	badTmp := filepath.Join(badBase, "tmp")
	badStock := filepath.Join(badTmp, "u60-stock-web")
	badSlot := filepath.Join(badData, "u60-runtime", "companion", "versions", "0.3.4")
	badPub := filepath.Join(badData, "u60-web", "public")
	for _, d := range []string{badStock, filepath.Join(badSlot, "meta"), filepath.Join(badSlot, "web-public"), badPub} {
		_ = os.MkdirAll(d, 0755)
	}
	for rel, raw := range stockFiles {
		dst := filepath.Join(badStock, rel)
		_ = os.MkdirAll(filepath.Dir(dst), 0755)
		if rel == "js/auth/home.js" {
			raw = []byte("corrupted stock home.js")
		}
		_ = os.WriteFile(dst, raw, 0644)
	}
	_ = os.WriteFile(filepath.Join(badSlot, "meta", "factory-web-B31.sha256"), []byte(manifest), 0600)
	_ = atomicSymlink(filepath.Join("versions", "0.3.4"), filepath.Join(badData, "u60-runtime", "companion", "current"))

	badApp := &App{dataRoot: badData, tmpRoot: badTmp, stockWebDir: badStock}
	if _, err := badApp.reconcileCurrentCompanionWebAssets("B31"); err == nil {
		t.Fatal("expected corrupted stock home.js to fail B31 reconcile")
	}
	if _, err := os.Stat(filepath.Join(badPub, "js", "auth", "home.js")); !os.IsNotExist(err) {
		t.Fatal("expected home.js not to be written when stock verification fails")
	}
}
