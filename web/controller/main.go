// Authenticated web-only controller. Called by panel-web through stdin.
// Credentials stay in device memory/config; no arbitrary shell or URL proxy API.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

type M = map[string]any
type Request struct {
	Action string `json:"action"`
	Args   M      `json:"args"`
}
type App struct {
	root, tsSock, panelDir            string
	dataRoot, runtimeRoot, tmpRoot    string
	stockWebDir                       string
	apiBase                           string
	http                              *http.Client
	updateDirectHTTP, updateProxyHTTP *http.Client
	validate                          func(string) error
	reload                            func() error
	testAPI                           func(string, string, any) (M, error)
	testTrustRoots                    *TrustRootsFile
	testDeviceEnv                     func() DeviceUpdateEnv
	testHealthVerify                  func(map[string]bool) error
	testLookupIPv4                    func(context.Context, string) ([]string, error)
}

func fail(s string) M    { return M{"ok": false, "message": s} }
func success(s string) M { return M{"ok": true, "message": s} }
func text(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
func obj(v any) M {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return M{}
}
func arr(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return nil
}
func selectableNodes(proxies M, group M) []any {
	selectable := make([]any, 0, len(arr(group["all"])))
	for _, candidate := range arr(group["all"]) {
		name, ok := candidate.(string)
		if !ok {
			continue
		}
		if name == "DIRECT" || name == "REJECT" || name == "REJECT-DROP" || name == "PASS" || name == "PASS-RULE" || name == "COMPATIBLE" {
			continue
		}
		if providerMetaName(name) {
			continue
		}
		member := obj(proxies[name])
		if _, nested := member["all"]; nested {
			continue
		}
		selectable = append(selectable, name)
	}
	return selectable
}

func providerMetaName(name string) bool {
	return strings.HasPrefix(name, "剩余流量：") || strings.HasPrefix(name, "套餐到期：") || strings.HasPrefix(name, "过滤掉")
}

// activeSelectorPath walks the selector chain reached by the active rule or
// global root. Nested subscription selectors stay out of the initial leaf list.
func activeSelectorPath(proxies M, root string) []any {
	path := []any{}
	seen := map[string]bool{}
	for depth := 0; depth < 16 && root != ""; depth++ {
		if seen[root] {
			return nil
		}
		seen[root] = true
		group := obj(proxies[root])
		if !strings.EqualFold(text(group["type"]), "Selector") || group["all"] == nil {
			return path
		}
		path = append(path, root)
		selected := text(group["now"])
		if selected == "" {
			return path
		}
		nested := obj(proxies[selected])
		if !strings.EqualFold(text(nested["type"]), "Selector") || nested["all"] == nil {
			return path
		}
		root = selected
	}
	return nil
}
func activeSelectorGroup(proxies M, root string) string {
	path := activeSelectorPath(proxies, root)
	if len(path) == 0 {
		return ""
	}
	return text(path[len(path)-1])
}

// pathNode is the node the last group on the path currently resolves to.
func pathNode(proxies M, path []any) string {
	if len(path) == 0 {
		return ""
	}
	return text(obj(proxies[text(path[len(path)-1])])["now"])
}
func number(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}
func boolv(v any) bool    { b, _ := v.(bool); return b }
func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func named(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(n.Content)-1; i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}
func nstr(n *yaml.Node, key string) string {
	v := named(n, key)
	if v == nil {
		return ""
	}
	return v.Value
}
func nset(n *yaml.Node, key string, value any) {
	v := &yaml.Node{}
	v.Encode(value)
	for i := 0; i < len(n.Content)-1; i += 2 {
		if n.Content[i].Value == key {
			n.Content[i+1] = v
			return
		}
	}
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
}
func ndel(n *yaml.Node, key string) {
	for i := 0; i < len(n.Content)-1; i += 2 {
		if n.Content[i].Value == key {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			return
		}
	}
}
func stringsOf(n *yaml.Node) []string {
	var a []string
	if n != nil && n.Kind == yaml.SequenceNode {
		for _, v := range n.Content {
			if v.Kind == yaml.ScalarNode {
				a = append(a, v.Value)
			}
		}
	}
	return a
}
func has(a []string, s string) bool {
	for _, v := range a {
		if v == s {
			return true
		}
	}
	return false
}
func names(m M) []string {
	a := make([]string, 0, len(m))
	for n := range m {
		a = append(a, n)
	}
	sort.Strings(a)
	return a
}
func (a *App) config() ([]byte, *yaml.Node, error) {
	b, e := os.ReadFile(filepath.Join(a.root, "config.yaml"))
	if e != nil || len(b) > 2<<20 {
		return nil, nil, errors.New("无法读取当前配置")
	}
	d := &yaml.Node{}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	if dec.Decode(d) != nil || len(d.Content) != 1 || d.Content[0].Kind != yaml.MappingNode {
		return nil, nil, errors.New("当前配置格式无效")
	}
	var more yaml.Node
	if dec.Decode(&more) != io.EOF {
		return nil, nil, errors.New("不支持多文档配置")
	}
	return b, d.Content[0], nil
}
func (a *App) api(method, path string, data any) (M, error) {
	if a.testAPI != nil {
		return a.testAPI(method, path, data)
	}
	_, root, e := a.config()
	if e != nil {
		return nil, e
	}
	secret := nstr(root, "secret")
	var body io.Reader
	if data != nil {
		b, _ := json.Marshal(data)
		body = bytes.NewReader(b)
	}
	base := a.apiBase
	if base == "" {
		base = "http://127.0.0.1:19090"
	}
	req, e := http.NewRequest(method, base+path, body)
	if e != nil {
		return nil, errors.New("请求格式无效")
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	r, e := a.http.Do(req)
	if e != nil {
		return nil, errors.New("Clash 接口暂不可用")
	}
	defer r.Body.Close()
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		return nil, errors.New("Clash 拒绝请求")
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if e != nil || len(b) >= 4<<20 {
		return nil, errors.New("Clash 响应过大")
	}
	if len(b) == 0 {
		return M{}, nil
	}
	var out M
	if json.Unmarshal(b, &out) != nil {
		return nil, errors.New("Clash 响应无效")
	}
	return out, nil
}
func (a *App) ts(method, path string, data any) (M, error) {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", a.tsSock)
	}}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 8 * time.Second}
	var body io.Reader
	if data != nil {
		b, _ := json.Marshal(data)
		body = bytes.NewReader(b)
	}
	r, e := http.NewRequest(method, "http://local-tailscaled.sock/localapi/v0/"+path, body)
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "application/json")
	res, e := c.Do(r)
	if e != nil {
		return nil, errors.New("Tailscale 本地接口暂不可用")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("Tailscale 拒绝请求")
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if e != nil || len(b) >= 2<<20 {
		return nil, errors.New("Tailscale 响应过大")
	}
	var result M
	if json.Unmarshal(b, &result) != nil {
		return nil, errors.New("Tailscale 响应无效")
	}
	return result, nil
}
func (a *App) clashState() M {
	b, root, e := a.config()
	if e != nil {
		return fail(e.Error())
	}
	out := success("")
	out["revision"] = sha(b)
	pp := named(root, "proxy-providers")
	runtime, _ := a.api("GET", "/providers/proxies", nil)
	live := obj(runtime["providers"])
	providers := []any{}
	if pp != nil {
		for i := 0; i < len(pp.Content)-1; i += 2 {
			n := pp.Content[i].Value
			p := pp.Content[i+1]
			if nstr(p, "type") != "http" {
				continue
			}
			u, _ := url.Parse(nstr(p, "url"))
			host := ""
			if u != nil {
				host = u.Hostname()
			}
			pLive := obj(live[n])
			providers = append(providers, M{"name": n, "host": host, "interval": number(nstr(p, "interval")), "count": len(arr(pLive["proxies"])), "updated": pLive["updatedAt"], "usage": pLive["subscriptionInfo"], "download_proxy": nstr(p, "proxy")})
		}
	}
	out["providers"] = providers
	groups := []any{}
	groupNames := []string{}
	// Read the active mode once and use it for both the path projection and
	// the core liveness verdict.
	rootPolicy, mode := a.activeRoot()
	all, proxyErr := a.api("GET", "/proxies", nil)
	proxies := obj(all["proxies"])
	// A readable mode alone does not prove the core is serving its proxy API.
	// Keep the web verdict aligned with the screen adapter: both /configs and
	// /proxies must answer before the core is reported as running.
	coreOnline := mode != "" && proxyErr == nil
	out["online"] = coreOnline
	for _, n := range names(proxies) {
		p := obj(proxies[n])
		if _, ok := p["all"]; ok {
			groups = append(groups, M{"name": n, "type": p["type"], "selected": p["now"], "nodes": p["all"], "selectable_nodes": selectableNodes(proxies, p)})
		}
	}
	// Prefer the selector currently reached by the active rule/global root.
	// This keeps nested subscription selectors out of the initial leaf list.
	path := activeSelectorPath(proxies, rootPolicy)
	activeGroup := ""
	if len(path) > 0 {
		activeGroup = text(path[len(path)-1])
	}
	out["active_group"] = activeGroup
	out["active_path"] = path
	out["active_node"] = pathNode(proxies, path)
	out["mode"] = mode
	out["core_online"] = coreOnline
	profile := a.networkProfile()
	out["profile"] = profile
	out["takeover"] = profile == "clash"
	// A single verdict keeps "configured", "core running" and "traffic really
	// redirected" from being conflated in either UI. profileVerify is a
	// read-only receipt from the network owner, so a missing or partial
	// redirect downgrades the claim instead of showing a false takeover.
	verify, verr := a.profileVerify()
	redirect := obj(verify["redirect"])
	tcpOK := verr == nil && boolv(redirect["prerouting_tcp"])
	dnsOK := verr == nil && boolv(redirect["dns"])
	out["coverage_checked"] = verr == nil
	out["coverage_tcp"] = tcpOK
	out["coverage_dns"] = dnsOK
	out["coverage_udp443_reject"] = verr == nil && boolv(redirect["udp443_reject"])
	out["coverage_guard"] = verr == nil && boolv(redirect["guard"])
	out["ipv6_default_route"] = verr == nil && boolv(verify["ipv6_default_route"])
	verdict, verdictText := coverageVerdict(profile, mode, coreOnline, tcpOK, dnsOK, verr == nil, boolv(redirect["guard"]))
	out["verdict"] = verdict
	out["verdict_text"] = verdictText
	out["scope"] = M{"level": "ipv4_tcp_dns", "label": "IPv4 TCP 与 DNS", "udp": false, "ipv6": false}
	out["active_path_label"] = "默认代理路径"
	out["prefs"] = a.panelPrefs()
	out["release"] = a.installedRelease()
	gn := named(root, "proxy-groups")
	if gn != nil {
		for _, g := range gn.Content {
			if nstr(g, "type") == "select" {
				groupNames = append(groupNames, nstr(g, "name"))
			}
		}
	}
	out["groups"] = groups
	out["destination_groups"] = groupNames
	rules, _ := a.api("GET", "/rules", nil)
	out["rules"] = rules["rules"]
	out["local_rules"] = localRules(b)
	mHost, mDomain, mIP := mirrorDirectTarget(a.activeMirrorBase())
	out["mirror_host"] = mHost
	out["mirror_domain"] = mDomain
	if mIP != "" {
		out["mirror_ip"] = mIP
	}
	cs, _ := a.api("GET", "/connections", nil)
	connections := []any{}
	allCon := arr(cs["connections"])
	for i, v := range allCon {
		if i >= 200 {
			break
		}
		c := obj(v)
		md := obj(c["metadata"])
		connections = append(connections, M{"id": c["id"], "host": md["host"], "source": md["sourceIP"], "destination": md["destinationIP"], "port": md["destinationPort"], "network": md["network"], "chains": c["chains"], "rule": c["rule"], "rule_payload": c["rulePayload"], "download": c["download"], "upload": c["upload"]})
	}
	out["connections"] = connections
	out["connection_count"] = len(allCon)
	return out
}

// coverageVerdict folds the separate facts into the one sentence the UI shows.
// It never claims takeover unless the forwarding rules were actually read back.
func coverageVerdict(profile, mode string, coreOnline, tcp, dns, verified, guard bool) (string, string) {
	switch profile {
	case "clash":
		if !coreOnline {
			return "core_down", "代理核心未运行，当前无法代理"
		}
		if !verified {
			return "unverified", "已配置代理，转发规则未能核验"
		}
		if tcp && dns {
			if mode == "global" {
				return "takeover", "全局代理已接管 IPv4 TCP 与 DNS"
			}
			return "takeover", "规则代理已接管 IPv4 TCP 与 DNS"
		}
		return "partial", "转发不完整：TCP 或 DNS 未生效"
	case "tailscale":
		return "tailscale", "当前为 Tailscale 出口，未启用代理转发"
	case "error":
		if guard {
			return "error_guarded", "异常状态：转发已被阻断，请检查出口"
		}
		return "error", "异常状态：转发可能未阻断，请检查出口"
	}
	return "direct", "未启用代理，当前直连"
}

// panelPrefs mirrors the device-side preference file written by the panel
// control adapter. It is read-only here so only one writer mutates the file.
// installedRelease reports the release marker the installer wrote, so the UI
// states the installed version instead of inferring it from the running build.
func (a *App) installedRelease() string {
	b, e := os.ReadFile(a.panelPath("portable-release"))
	if e != nil || len(b) > 128 {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func (a *App) panelPrefs() M {
	out := M{"favorites": []any{}, "recents": []any{}, "delays": M{}}
	b, e := os.ReadFile(filepath.Join(a.root, "panel-prefs.json"))
	if e != nil || len(b) > 65536 {
		return out
	}
	var raw M
	if json.Unmarshal(b, &raw) != nil {
		return out
	}
	if arr(raw["favorites"]) != nil {
		out["favorites"] = raw["favorites"]
	}
	if arr(raw["recents"]) != nil {
		out["recents"] = raw["recents"]
	}
	if m, ok := raw["delays"].(map[string]any); ok {
		out["delays"] = m
	}
	return out
}
func (a *App) selectProxy(args M) M {
	group, node := text(args["group"]), text(args["name"])
	if group == "" || node == "" || len(group) > 512 || len(node) > 512 {
		return fail("请选择有效的策略组和节点")
	}
	path := "/proxies/" + url.PathEscape(group)
	before, err := a.api("GET", path, nil)
	if err != nil {
		return fail(err.Error())
	}
	if !strings.EqualFold(text(before["type"]), "Selector") {
		return fail("目标不是可手动切换的策略组")
	}
	found := false
	for _, candidate := range arr(before["all"]) {
		if text(candidate) == node {
			found = true
			break
		}
	}
	if !found {
		return fail("节点已变化，请刷新后重试")
	}
	if _, err = a.api("PUT", path, M{"name": node}); err != nil {
		return fail(err.Error())
	}
	after, err := a.api("GET", path, nil)
	if err != nil || text(after["now"]) != node {
		return fail("切换结果未回读确认，请刷新状态后核对")
	}
	a.recordRecent(node)
	return success("节点已切换并回读确认，新连接将使用该节点")
}

// recordRecent keeps the shared recent-node list in sync for both UIs. The
// screen adapter writes the same file, so updates take the same exclusive lock
// and land through an atomic rename. Only node names are stored.
func (a *App) recordRecent(node string) {
	if node == "" || strings.ContainsAny(node, "\r\n\x00") || len(node) > 512 {
		return
	}
	_ = a.updatePrefs(func(prefs M) {
		recents := []any{node}
		for _, v := range arr(prefs["recents"]) {
			name := text(v)
			if name == "" || name == node {
				continue
			}
			if len(recents) >= 5 {
				break
			}
			recents = append(recents, name)
		}
		prefs["recents"] = recents
	})
}

// updatePrefs applies one mutation under the same lock file the panel uses and
// writes the result atomically at 0600.
func (a *App) updatePrefs(mutate func(M)) error {
	path := filepath.Join(a.root, "panel-prefs.json")
	lock, e := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	deadline := time.Now().Add(time.Second)
	for syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		if time.Now().After(deadline) {
			return errors.New("节点偏好正被另一项操作占用")
		}
		time.Sleep(25 * time.Millisecond)
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	prefs := M{"favorites": []any{}, "recents": []any{}, "delays": M{}}
	if b, e := os.ReadFile(path); e == nil && len(b) <= 65536 {
		var raw M
		if json.Unmarshal(b, &raw) == nil {
			if arr(raw["favorites"]) != nil {
				prefs["favorites"] = raw["favorites"]
			}
			if arr(raw["recents"]) != nil {
				prefs["recents"] = raw["recents"]
			}
			if m, ok := raw["delays"].(map[string]any); ok {
				prefs["delays"] = m
			}
		}
	}
	mutate(prefs)
	return atomicWrite(path, mustJSON(prefs), 0600)
}
func mustJSON(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil {
		return []byte("{}")
	}
	return b
}
func (a *App) toggleFavorite(args M) M {
	name := text(args["name"])
	if name == "" || len(name) > 512 || strings.ContainsAny(name, "\r\n\x00") {
		return fail("节点名称无效")
	}
	on := false
	if e := a.updatePrefs(func(prefs M) {
		out := []any{}
		removed := false
		for _, v := range arr(prefs["favorites"]) {
			existing := text(v)
			if existing == "" {
				continue
			}
			if existing == name {
				removed = true
				continue
			}
			out = append(out, existing)
		}
		if !removed {
			out = append([]any{name}, out...)
			if len(out) > 20 {
				out = out[:20]
			}
			on = true
		}
		prefs["favorites"] = out
	}); e != nil {
		return fail("节点偏好保存失败，请重试")
	}
	if on {
		return success("已加入收藏")
	}
	return success("已取消收藏")
}

// setMode applies the proxy mode through the shared writer lock and refuses to
// claim global proxying while GLOBAL still resolves to a direct policy.
func (a *App) setMode(args M) M {
	mode := text(args["mode"])
	if mode != "rule" && mode != "global" && mode != "direct" {
		return fail("无效的代理模式")
	}
	if mode == "global" {
		all, e := a.api("GET", "/proxies", nil)
		if e != nil {
			return fail("无法读取当前策略，未切换模式")
		}
		leaf := resolveSelectorLeaf(obj(all["proxies"]), "GLOBAL")
		switch leaf {
		case "", "DIRECT", "REJECT", "REJECT-DROP":
			return fail("全局代理需要先选择可用节点（当前 GLOBAL 指向直连）")
		}
	}
	before, e := a.api("GET", "/configs", nil)
	if e != nil {
		return fail("无法读取当前模式，未修改")
	}
	previous := text(before["mode"])
	if previous != "rule" && previous != "global" && previous != "direct" {
		return fail("无法读取当前模式，未修改")
	}
	if _, e = a.api("PATCH", "/configs", M{"mode": mode}); e != nil {
		return fail(e.Error())
	}
	after, e := a.api("GET", "/configs", nil)
	if e != nil || text(after["mode"]) != mode {
		if _, restoreErr := a.api("PATCH", "/configs", M{"mode": previous}); restoreErr != nil {
			return fail("模式回读不一致，恢复原模式也未确认，请刷新核对")
		}
		return fail("模式回读不一致，已恢复原模式")
	}
	if e = a.persistMode(mode); e != nil {
		if _, restoreErr := a.api("PATCH", "/configs", M{"mode": previous}); restoreErr != nil {
			return fail("模式保存失败，运行模式恢复也未确认，请刷新核对")
		}
		return fail("模式保存失败，已恢复原运行模式")
	}
	labels := map[string]string{"rule": "规则分流", "global": "全局代理", "direct": "直连模式"}
	return success("分流模式已切换为" + labels[mode] + "并回读确认")
}
func resolveSelectorLeaf(proxies M, group string) string {
	name := group
	for depth := 0; depth < 16 && name != ""; depth++ {
		node := obj(proxies[name])
		if len(node) == 0 {
			// A provider leaf has no entry in the top-level /proxies object.
			// Only the starting group must exist; later misses are the leaf.
			if depth == 0 {
				return ""
			}
			return name
		}
		next := text(node["now"])
		if next == "" {
			return name
		}
		name = next
	}
	return ""
}

// persistMode writes the same "mode" sidecar the panel adapter maintains so a
// restart keeps the chosen mode without rewriting the whole config.
func (a *App) persistMode(mode string) error {
	return atomicWrite(filepath.Join(a.root, "mode"), []byte(mode+"\n"), 0600)
}

// setAutoSelect adds or updates a bounded url-test group that follows a
// subscription provider, or removes it again for manual control. Latency-based
// selection reuses the core's own health checks instead of a new scheduler.
func (a *App) setAutoSelect(args M) M {
	group := strings.TrimSpace(text(args["group"]))
	provider := strings.TrimSpace(text(args["provider"]))
	enable := boolv(args["enabled"])
	if group == "" {
		group = "自动选择"
	}
	if !validName(group) || strings.ContainsAny(group, ",") {
		return fail("自动选择策略组名称无效")
	}
	old, root, e := a.config()
	if e != nil {
		return fail(e.Error())
	}
	groups := named(root, "proxy-groups")
	if groups == nil || groups.Kind != yaml.SequenceNode {
		return fail("当前配置缺少标准策略组结构")
	}
	existing := -1
	for i, g := range groups.Content {
		if nstr(g, "name") == group {
			existing = i
		}
	}
	if !enable {
		if existing < 0 {
			return success("自动选择策略组不存在，未修改")
		}
		// Refuse to delete a group a rule or another group still references.
		for _, rule := range stringsOf(named(root, "rules")) {
			for _, part := range strings.Split(rule, ",")[1:] {
				if part == group {
					return fail("分流规则仍引用自动选择组，请先调整规则")
				}
			}
		}
		for _, g := range groups.Content {
			if has(stringsOf(named(g, "proxies")), group) || has(stringsOf(named(g, "use")), group) {
				return fail("其他策略组仍引用自动选择组，请先调整")
			}
		}
		kept := append([]*yaml.Node{}, groups.Content[:existing]...)
		kept = append(kept, groups.Content[existing+1:]...)
		groups.Content = kept
	} else {
		if provider == "" {
			return fail("请选择要自动选择的订阅")
		}
		pp := named(root, "proxy-providers")
		if pp == nil || named(pp, provider) == nil {
			return fail("订阅不存在")
		}
		node := &yaml.Node{}
		node.Encode(M{
			"name":            group,
			"type":            "url-test",
			"use":             []string{provider},
			"url":             "https://www.gstatic.com/generate_204",
			"interval":        300,
			"tolerance":       50,
			"lazy":            true,
			"expected-status": "204",
		})
		if existing >= 0 {
			groups.Content[existing] = node
		} else {
			groups.Content = append(groups.Content, node)
			// Make the new group reachable from GLOBAL without disturbing rules.
			for _, g := range groups.Content {
				if nstr(g, "name") != "GLOBAL" {
					continue
				}
				edges := stringsOf(named(g, "proxies"))
				if !has(edges, group) {
					nset(g, "proxies", append(edges, group))
				}
			}
		}
	}
	next, e := replaceBlocks(old, root, []string{"proxy-groups"})
	if e != nil {
		return fail(e.Error())
	}
	if e = a.apply(old, next, nil); e != nil {
		return fail(e.Error())
	}
	if !enable {
		return success("自动选择已关闭；当前节点选择保持不变")
	}
	return success("自动选择已启用：按连通延迟在 300 秒间隔内自动切换，容差 50 ms")
}

// activeRoot returns the policy reached by the active mode and the live mode.
// An empty mode means the core did not answer.
func (a *App) activeRoot() (string, string) {
	cfg, e := a.api("GET", "/configs", nil)
	if e != nil {
		return "", ""
	}
	mode := text(cfg["mode"])
	switch mode {
	case "global":
		return "GLOBAL", mode
	case "rule":
		if liveRules, e := a.api("GET", "/rules", nil); e == nil {
			for _, rule := range arr(liveRules["rules"]) {
				entry := obj(rule)
				if strings.EqualFold(text(entry["type"]), "Match") {
					return text(entry["proxy"]), mode
				}
			}
		}
	}
	return "", mode
}
func (a *App) panelPath(name string) string {
	dir := a.panelDir
	if dir == "" {
		dir = "/data/u60-panel"
	}
	return filepath.Join(dir, name)
}

// networkProfile mirrors the panel's own state reader: unknown values mean direct.
func (a *App) networkProfile() string {
	p := "direct"
	if b, e := os.ReadFile(a.panelPath("network-profile")); e == nil {
		p = strings.TrimSpace(string(b))
	}
	switch p {
	case "clash", "direct", "tailscale", "error":
		return p
	}
	return "direct"
}

// profileVerify asks the network owner for a read-only coverage receipt.
func (a *App) profileVerify() (M, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, a.panelPath("network-profile.sh"), "verify").Output()
	if e != nil || len(b) > 65536 {
		return nil, errors.New("网络协调脚本未返回覆盖状态")
	}
	var out M
	if json.Unmarshal(b, &out) != nil {
		return nil, errors.New("网络覆盖状态响应无效")
	}
	return out, nil
}
func coverage(ok bool) string {
	if ok {
		return "已生效"
	}
	return "未确认"
}

// clashDiagnose separates "the core is running" from "traffic is redirected"
// and reports the parts that are honestly not proxied.
func (a *App) clashDiagnose() M {
	lines := []string{}
	version := ""
	if v, e := a.api("GET", "/version", nil); e == nil {
		version = strings.TrimSpace(text(v["version"]))
	}
	if version != "" {
		lines = append(lines, "核心：运行中 · "+version)
	} else {
		lines = append(lines, "核心：未运行或本机接口不可用")
	}
	profile := a.networkProfile()
	switch profile {
	case "clash":
		lines = append(lines, "接管：已启用 Clash 出口，IPv4 TCP 与 DNS 走代理")
	case "tailscale":
		lines = append(lines, "接管：当前为 Tailscale 出口，未启用 Clash 转发")
	case "error":
		lines = append(lines, "接管：异常状态，转发可能已被阻断，请检查出口")
	default:
		lines = append(lines, "接管：未启用，当前直连")
	}
	verify, verr := a.profileVerify()
	red := obj(verify["redirect"])
	if verr != nil {
		lines = append(lines, "转发规则：无法核验 · 网络协调脚本不可用")
	} else {
		lines = append(lines, "转发规则：TCP "+coverage(boolv(red["prerouting_tcp"]))+" · DNS "+coverage(boolv(red["dns"]))+" · UDP 443 拒绝 "+coverage(boolv(red["udp443_reject"])))
		if boolv(red["guard"]) {
			lines = append(lines, "失败保护：正在阻断经过本机的转发（fail-closed）")
		}
	}
	switch {
	case verr == nil && boolv(red["ipv6_redirect"]):
		lines = append(lines, "IPv6：已重定向")
	case verr == nil && boolv(verify["ipv6_default_route"]):
		lines = append(lines, "IPv6：未代理，但存在 IPv6 默认路由，客户端可能绕过代理")
	default:
		lines = append(lines, "IPv6：未代理")
	}
	lines = append(lines, "UDP：未代理，443 以外的 UDP 按直连处理")
	if path := a.diagnosePath(); path != "" {
		lines = append(lines, "当前路径："+path)
	} else {
		lines = append(lines, "当前路径：未确认，请核对分流模式与代理规则")
	}
	report := make([]any, 0, len(lines))
	for _, line := range lines {
		report = append(report, line)
	}
	return M{"ok": true, "message": "代理覆盖自检完成", "report": M{"title": "代理覆盖自检", "lines": report}}
}
func (a *App) diagnosePath() string {
	all, e := a.api("GET", "/proxies", nil)
	if e != nil {
		return ""
	}
	proxies := obj(all["proxies"])
	root, mode := a.activeRoot()
	path := activeSelectorPath(proxies, root)
	if len(path) == 0 {
		return ""
	}
	head := "MATCH"
	if mode == "global" {
		head = "GLOBAL"
	}
	steps := []string{head}
	for _, group := range path {
		steps = append(steps, text(group))
	}
	if node := pathNode(proxies, path); node != "" {
		steps = append(steps, node)
	}
	return strings.Join(steps, " → ")
}
func localRules(b []byte) []any {
	out := []any{}
	for _, entry := range parseLocalRuleEntries(b) {
		out = append(out, M{"index": len(out), "rule": entry.rule, "enabled": entry.enabled})
	}
	return out
}

type localRuleEntry struct {
	rule    string
	enabled bool
}

func parseLocalRuleEntries(b []byte) []localRuleEntry {
	out := []localRuleEntry{}
	active := false
	for _, line := range strings.Split(string(b), "\n") {
		if line == "  # U60-PANEL-RULES-BEGIN" {
			active = true
			continue
		}
		if line == "  # U60-PANEL-RULES-END" {
			break
		}
		if !active {
			continue
		}
		on := strings.HasPrefix(line, "  - ")
		off := strings.HasPrefix(line, "  # off - ")
		if on || off {
			prefix := 4
			if off {
				prefix = 10
			}
			out = append(out, localRuleEntry{rule: line[prefix:], enabled: on})
		}
	}
	return out
}

func isPublicIPv4(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	if !v4.IsGlobalUnicast() || v4.IsPrivate() || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsLinkLocalMulticast() || v4.IsMulticast() || v4.IsUnspecified() {
		return false
	}
	if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return false
	}
	if v4[0] == 198 && (v4[1] == 18 || v4[1] == 19) {
		return false
	}
	return true
}

func mirrorDirectTarget(rawBase string) (host, domain, ipLiteral string) {
	rawBase = strings.TrimSpace(rawBase)
	if rawBase == "" {
		return "", "", ""
	}
	u, err := url.Parse(rawBase)
	if err != nil {
		return "", "", ""
	}
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if host == "" {
		return "", "", ""
	}
	if ip := net.ParseIP(host); ip != nil {
		if isPublicIPv4(ip) {
			return host, "", ip.To4().String()
		}
		return "", "", ""
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return host, host, ""
	}
	for _, l := range labels {
		if l == "" {
			return "", "", ""
		}
	}
	if len(labels) == 2 {
		return host, host, ""
	}
	last := labels[len(labels)-1]
	penult := labels[len(labels)-2]
	if len(last) == 2 && (penult == "com" || penult == "net" || penult == "org" || penult == "gov" || penult == "edu" || penult == "co" || penult == "ac") && len(labels) >= 3 {
		return host, strings.Join(labels[len(labels)-3:], "."), ""
	}
	return host, strings.Join(labels[len(labels)-2:], "."), ""
}

func (a *App) activeMirrorBase() string {
	cfg := a.loadUpdateConfig()
	return strings.TrimSpace(cfg.MirrorBase)
}

func (a *App) resolvePublicIPv4(host string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var raw []string
	var err error
	if a.testLookupIPv4 != nil {
		raw, err = a.testLookupIPv4(ctx, host)
	} else {
		ips, lookupErr := net.DefaultResolver.LookupIP(ctx, "ip4", host)
		err = lookupErr
		for _, ip := range ips {
			raw = append(raw, ip.String())
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, 4)
	for _, s := range raw {
		ip := net.ParseIP(strings.TrimSpace(s))
		if !isPublicIPv4(ip) {
			continue
		}
		norm := ip.To4().String()
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	sort.Strings(out)
	if len(out) > 4 {
		out = out[:4]
	}
	return out, err
}

func directDomainPattern(rule string) string {
	parts := strings.Split(rule, ",")
	if len(parts) < 3 || parts[2] != "DIRECT" {
		return ""
	}
	isSuffix := parts[0] == "DOMAIN-SUFFIX"
	if !isSuffix && parts[0] != "DOMAIN" {
		return ""
	}
	pat := strings.TrimLeft(parts[1], ".")
	if pat == "" || strings.ContainsAny(pat, " \t\r\n,'\"\\#") {
		return ""
	}
	if isSuffix {
		return "+." + pat
	}
	return pat
}

func findTopLevelKey(cfg, keyNL string) int {
	if strings.HasPrefix(cfg, keyNL) {
		return 0
	}
	idx := strings.Index(cfg, "\n"+keyNL)
	if idx < 0 {
		return -1
	}
	return idx + 1
}

func findSectionEnd(cfg string, bodyStart int) int {
	pos := bodyStart
	for pos < len(cfg) {
		nl := strings.IndexByte(cfg[pos:], '\n')
		next := len(cfg)
		if nl >= 0 {
			next = pos + nl + 1
		}
		c := cfg[pos]
		if c != ' ' && c != '\t' && c != '#' && c != '\n' && c != '\r' {
			return pos
		}
		pos = next
	}
	return len(cfg)
}

func findDNSSubkey(cfg, subkeyNL string) (ins int, dnsEnd int, ok bool) {
	dnsIdx := findTopLevelKey(cfg, "dns:\n")
	if dnsIdx < 0 {
		return 0, 0, false
	}
	dnsEnd = findSectionEnd(cfg, dnsIdx+len("dns:\n"))
	subIdx := strings.Index(cfg[dnsIdx+4:dnsEnd], subkeyNL)
	if subIdx < 0 {
		return 0, dnsEnd, false
	}
	ins = dnsIdx + 4 + subIdx + len(subkeyNL)
	if ins > dnsEnd {
		return 0, dnsEnd, false
	}
	return ins, dnsEnd, true
}

func findSubkeyEnd(cfg string, subStart, dnsEnd int) int {
	pos := subStart
	for pos < dnsEnd {
		nl := strings.IndexByte(cfg[pos:dnsEnd], '\n')
		next := dnsEnd
		if nl >= 0 {
			next = pos + nl + 1
		}
		if pos+2 < dnsEnd && cfg[pos] == ' ' && cfg[pos+1] == ' ' {
			c := cfg[pos+2]
			if c != ' ' && c != '\t' && c != '#' && c != '\n' && c != '\r' {
				return pos
			}
		}
		pos = next
	}
	return dnsEnd
}

func findMarkedSpan(s string, start, end int, beginMk, endMk string) (blkStart, blkEnd int, found, ok bool) {
	sub := s[start:end]
	b := strings.Index(sub, beginMk)
	e := strings.Index(sub, endMk)
	if (b >= 0) != (e >= 0) {
		return 0, 0, false, false
	}
	if b >= 0 {
		if e < b+len(beginMk) {
			return 0, 0, false, false
		}
		return start + b, start + e + len(endMk), true, true
	}
	return start, start, false, true
}

func policyHasExternalKey(cfg string, subStart, subEnd, skipStart, skipEnd int, skipFound bool, pat string) bool {
	pos := subStart
	for pos < subEnd {
		nl := strings.IndexByte(cfg[pos:subEnd], '\n')
		next := subEnd
		if nl >= 0 {
			next = pos + nl + 1
		}
		if skipFound && pos >= skipStart && pos < skipEnd {
			pos = next
			continue
		}
		line := strings.TrimLeft(cfg[pos:next], " \t")
		if line != "" && line[0] != '#' && line[0] != '\n' && line[0] != '\r' {
			if strings.HasPrefix(line, pat+":") || strings.HasPrefix(line, "'"+pat+"':") || strings.HasPrefix(line, `"`+pat+`":`) {
				return true
			}
		}
		pos = next
	}
	return false
}

func syncDirectDNSAndSniffer(cfg string, rules []localRuleEntry) (string, error) {
	seen := map[string]bool{}
	patterns := make([]string, 0, len(rules))
	for _, r := range rules {
		if !r.enabled {
			continue
		}
		pat := directDomainPattern(r.rule)
		if pat != "" && !seen[pat] {
			seen[pat] = true
			patterns = append(patterns, pat)
		}
	}

	ins, dnsEnd, hasFakeIP := findDNSSubkey(cfg, "\n  fake-ip-filter:\n")
	if hasFakeIP {
		subEnd := findSubkeyEnd(cfg, ins, dnsEnd)
		b, e, found, ok := findMarkedSpan(cfg, ins, subEnd, "    # U60-PANEL-FAKEIP-BEGIN\n", "    # U60-PANEL-FAKEIP-END\n")
		if !ok {
			return "", errors.New("fake-ip-filter 标记不完整")
		}
		var block string
		if len(patterns) > 0 {
			var sb strings.Builder
			sb.WriteString("    # U60-PANEL-FAKEIP-BEGIN\n")
			for _, pat := range patterns {
				sb.WriteString("    - '")
				sb.WriteString(pat)
				sb.WriteString("'\n")
			}
			sb.WriteString("    # U60-PANEL-FAKEIP-END\n")
			block = sb.String()
		}
		if len(patterns) > 0 || found {
			cfg = cfg[:b] + block + cfg[e:]
		}
	}

	ins, dnsEnd, hasPolicy := findDNSSubkey(cfg, "\n  nameserver-policy:\n")
	if hasPolicy {
		subEnd := findSubkeyEnd(cfg, ins, dnsEnd)
		b, e, found, ok := findMarkedSpan(cfg, ins, subEnd, "    # U60-PANEL-DNS-BEGIN\n", "    # U60-PANEL-DNS-END\n")
		if !ok {
			return "", errors.New("nameserver-policy 标记不完整")
		}
		var sb strings.Builder
		sb.WriteString("    # U60-PANEL-DNS-BEGIN\n")
		emitted := 0
		for _, pat := range patterns {
			if policyHasExternalKey(cfg, ins, subEnd, b, e, found, pat) {
				continue
			}
			sb.WriteString("    '")
			sb.WriteString(pat)
			sb.WriteString("': [https://dns.alidns.com/dns-query, https://doh.pub/dns-query]\n")
			emitted++
		}
		sb.WriteString("    # U60-PANEL-DNS-END\n")
		if emitted > 0 {
			cfg = cfg[:b] + sb.String() + cfg[e:]
		} else if found {
			cfg = cfg[:b] + cfg[e:]
		}
	}

	const managedSniffer = "sniffer:\n" +
		"  # U60-PANEL-SNIFFER-MANAGED\n" +
		"  enable: true\n" +
		"  parse-pure-ip: true\n" +
		"  override-destination: false\n" +
		"  sniff:\n" +
		"    HTTP:\n" +
		"      ports: [80]\n" +
		"    TLS:\n" +
		"      ports: [443]\n" +
		"  skip-domain:\n" +
		"    - 'Mijia Cloud'\n" +
		"    - '+.push.apple.com'\n" +
		"  # U60-PANEL-SNIFFER-END\n"
	snIdx := findTopLevelKey(cfg, "sniffer:\n")
	if snIdx >= 0 {
		snEnd := findSectionEnd(cfg, snIdx+len("sniffer:\n"))
		mgrIdx := strings.Index(cfg[snIdx:snEnd], "  # U60-PANEL-SNIFFER-MANAGED\n")
		if mgrIdx >= 0 {
			endIdx := strings.Index(cfg[snIdx+mgrIdx:snEnd], "  # U60-PANEL-SNIFFER-END\n")
			if endIdx < 0 {
				return "", errors.New("sniffer 标记不完整")
			}
			if len(patterns) == 0 {
				cfg = cfg[:snIdx] + cfg[snEnd:]
			}
		}
	} else if hasFakeIP && len(patterns) > 0 {
		rulesIdx := findTopLevelKey(cfg, "rules:\n")
		if rulesIdx < 0 {
			return "", errors.New("配置缺少 rules")
		}
		cfg = cfg[:rulesIdx] + managedSniffer + cfg[rulesIdx:]
	}
	return cfg, nil
}

func writeLocalRuleEntries(cfg string, rules []localRuleEntry) (string, error) {
	rulesIdx := findTopLevelKey(cfg, "rules:\n")
	if rulesIdx < 0 {
		return "", errors.New("配置缺少 rules")
	}
	insert := rulesIdx + len("rules:\n")
	const beginMk = "  # U60-PANEL-RULES-BEGIN\n"
	const endMk = "  # U60-PANEL-RULES-END\n"
	b := strings.Index(cfg[insert:], beginMk)
	e := strings.Index(cfg[insert:], endMk)
	if (b >= 0) != (e >= 0) || b > 0 || (e >= 0 && e < len(beginMk)) {
		return "", errors.New("本地规则标记不完整")
	}
	tail := insert
	if b == 0 {
		tail = insert + e + len(endMk)
	}
	var sb strings.Builder
	sb.WriteString(cfg[:insert])
	sb.WriteString(beginMk)
	for _, r := range rules {
		if r.enabled {
			sb.WriteString("  - ")
		} else {
			sb.WriteString("  # off - ")
		}
		sb.WriteString(r.rule)
		sb.WriteByte('\n')
	}
	sb.WriteString(endMk)
	sb.WriteString(cfg[tail:])
	return syncDirectDNSAndSniffer(sb.String(), rules)
}

func (a *App) directMirror() M {
	old, _, e := a.config()
	if e != nil {
		return fail(e.Error())
	}
	host, domain, ipLit := mirrorDirectTarget(a.activeMirrorBase())
	if host == "" {
		return fail("当前未配置可用的 HTTPS 更新镜像源")
	}
	desired := make([]string, 0, 5)
	if domain != "" {
		desired = append(desired, fmt.Sprintf("DOMAIN-SUFFIX,%s,DIRECT", domain))
	}
	var ips []string
	var lookupErr error
	if ipLit != "" {
		ips = []string{ipLit}
	} else {
		ips, lookupErr = a.resolvePublicIPv4(host)
	}
	for _, ip := range ips {
		desired = append(desired, fmt.Sprintf("IP-CIDR,%s/32,DIRECT,no-resolve", ip))
	}
	if len(desired) == 0 {
		return fail("无法解析镜像源地址，请检查网络")
	}
	entries := parseLocalRuleEntries(old)
	for _, rule := range desired {
		var legacy string
		if strings.HasPrefix(rule, "IP-CIDR,") && strings.HasSuffix(rule, ",DIRECT,no-resolve") {
			legacy = strings.TrimSuffix(rule, ",no-resolve")
		}
		matched := false
		for i := range entries {
			if entries[i].rule == rule || (legacy != "" && entries[i].rule == legacy) {
				entries[i].rule = rule
				entries[i].enabled = true
				matched = true
				break
			}
		}
		if !matched {
			if len(entries) >= 100 {
				return fail("最多保存 100 条本地规则")
			}
			entries = append(entries, localRuleEntry{rule: rule, enabled: true})
		}
	}
	nextStr, err := writeLocalRuleEntries(string(old), entries)
	if err != nil {
		return fail(err.Error())
	}
	if err := a.apply(old, []byte(nextStr), nil); err != nil {
		return fail(err.Error())
	}
	_, _ = a.api("POST", "/cache/dns/flush", nil)
	msg := fmt.Sprintf("已为镜像源 %s 应用直连规则并同步 Fake-IP/国内解析：%s", host, strings.Join(desired, "；"))
	if len(ips) == 0 && lookupErr != nil {
		msg += "（公网 IPv4 暂未解析出，已写入域名直连）"
	}
	res := success(msg)
	res["rules"] = desired
	return res
}

// Replace only the selected top-level blocks, preserving every other byte,
// including proxy credentials, controller secret and screen rule comments.
func replaceBlocks(old []byte, root *yaml.Node, keys []string) ([]byte, error) {
	lines := bytes.SplitAfter(old, []byte("\n"))
	type change struct {
		start, end int
		data       []byte
	}
	changes := []change{}
	for _, key := range keys {
		v := named(root, key)
		if v == nil {
			return nil, errors.New("配置缺少 " + key)
		}
		start := -1
		end := len(lines)
		for i := 0; i < len(root.Content)-1; i += 2 {
			if root.Content[i].Value == key {
				start = root.Content[i].Line - 1
				if i+2 < len(root.Content) {
					end = root.Content[i+2].Line - 1
				}
				break
			}
		}
		wrapper := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v}}
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if enc.Encode(wrapper) != nil {
			return nil, errors.New("配置生成失败")
		}
		enc.Close()
		if start < 0 {
			return nil, errors.New("缺少可替换的配置段")
		}
		changes = append(changes, change{start, end, buf.Bytes()})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].start > changes[j].start })
	out := append([]byte(nil), old...)
	for _, c := range changes {
		begin, end := 0, 0
		for i, line := range lines {
			if i < c.start {
				begin += len(line)
			}
			if i < c.end {
				end += len(line)
			}
		}
		next := make([]byte, 0, len(out)+len(c.data))
		next = append(next, out[:begin]...)
		next = append(next, c.data...)
		next = append(next, out[end:]...)
		out = next
	}
	return out, nil
}
func atomicWrite(path string, b []byte, mode os.FileMode) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".u60-web-*")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if e = f.Chmod(mode); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e == nil {
		e = os.Rename(tmp, path)
	}
	return e
}
func (a *App) apply(old, next []byte, verify func() error) error {
	current, e := os.ReadFile(filepath.Join(a.root, "config.yaml"))
	if e != nil || !bytes.Equal(current, old) {
		return errors.New("配置已变化，请刷新后重试")
	}
	stage := filepath.Join(a.root, ".web-check.yaml")
	if e = atomicWrite(stage, next, 0600); e != nil {
		return errors.New("无法写入候选配置")
	}
	defer os.Remove(stage)
	if e = a.validate(stage); e != nil {
		return errors.New("候选配置未通过 Clash 校验，原配置未改动")
	}
	backupDir := filepath.Join(a.root, "web-backups")
	if e = os.MkdirAll(backupDir, 0700); e != nil {
		return errors.New("无法创建回退目录")
	}
	os.Chmod(backupDir, 0700)
	backup := filepath.Join(backupDir, time.Now().UTC().Format("20060102T150405.000000000")+".yaml")
	if e = atomicWrite(backup, old, 0600); e != nil {
		return errors.New("无法保存回退版本")
	}
	before, _ := a.api("GET", "/proxies", nil)
	selections := map[string]string{}
	for name, p := range obj(before["proxies"]) {
		x := obj(p)
		if text(x["type"]) == "Selector" {
			selections[name] = text(x["now"])
		}
	}
	current, e = os.ReadFile(filepath.Join(a.root, "config.yaml"))
	if e != nil || !bytes.Equal(current, old) {
		return errors.New("校验期间配置已变化，请刷新后重试")
	}
	if atomicWrite(filepath.Join(a.root, "config.yaml"), next, 0600) != nil {
		return errors.New("配置写入失败")
	}
	restoreSelection := func() error {
		after, e := a.api("GET", "/proxies", nil)
		if e != nil {
			return e
		}
		for group, node := range selections {
			p := obj(obj(after["proxies"])[group])
			if len(p) == 0 {
				continue
			}
			found := false
			for _, v := range arr(p["all"]) {
				if text(v) == node {
					found = true
					break
				}
			}
			if found && text(p["now"]) != node {
				if _, e = a.api("PUT", "/proxies/"+url.PathEscape(group), M{"name": node}); e != nil {
					return e
				}
			}
		}
		return nil
	}
	e = a.reload()
	if e == nil && verify != nil {
		e = verify()
	}
	if e == nil {
		e = restoreSelection()
	}
	if e != nil {
		if atomicWrite(filepath.Join(a.root, "config.yaml"), old, 0600) != nil {
			return errors.New("热加载失败且回退写入失败，请立即检查设备")
		}
		if a.reload() != nil || restoreSelection() != nil {
			return errors.New("配置已恢复，但运行状态回退未确认")
		}
		return errors.New("订阅应用未通过验证，已恢复原配置和节点选择")
	}
	files, _ := filepath.Glob(filepath.Join(backupDir, "*.yaml"))
	sort.Strings(files)
	for len(files) > 5 {
		os.Remove(files[0])
		files = files[1:]
	}
	return nil
}
func validName(s string) bool {
	return len(s) > 0 && len(s) <= 80 && !strings.ContainsAny(s, "\r\n\x00") && s != "DIRECT" && s != "REJECT" && s != "GLOBAL"
}
func validURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && len(s) <= 4096 && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && u.Fragment == "" && !strings.ContainsAny(s, "\r\n\x00")
}
func (a *App) saveSubscription(args M) M {
	old, root, e := a.config()
	if e != nil {
		return fail(e.Error())
	}
	if text(args["revision"]) != sha(old) {
		return fail("配置已变化，请刷新后重试")
	}
	name := text(args["name"])
	existing := text(args["existing"])
	if !validName(name) || existing != "" && existing != name {
		return fail("订阅名称无效；已有订阅名称不可更改")
	}
	pp := named(root, "proxy-providers")
	groups := named(root, "proxy-groups")
	if pp == nil || pp.Kind != yaml.MappingNode || groups == nil || groups.Kind != yaml.SequenceNode {
		return fail("当前配置缺少标准订阅或策略组结构")
	}
	p := named(pp, name)
	if existing == "" && p != nil {
		return fail("同名订阅已存在")
	}
	if existing != "" && (p == nil || nstr(p, "type") != "http") {
		return fail("原订阅已变化")
	}
	originalURL := nstr(p, "url")
	subURL := text(args["url"])
	if subURL == "" && p != nil {
		subURL = nstr(p, "url")
	}
	if !validURL(subURL) {
		return fail("请输入有效的 HTTP(S) Clash/Mihomo 订阅链接")
	}
	interval := number(args["interval"])
	if interval < 300 || interval > 604800 {
		return fail("更新间隔须为 300–604800 秒")
	}
	if p == nil {
		p = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		nset(pp, name, p)
		p = named(pp, name)
		nset(p, "type", "http")
		nset(p, "path", "./proxy_provider/web-"+sha([]byte(name))[:16]+".yaml")
		nset(p, "health-check", M{"enable": true, "url": "https://www.gstatic.com/generate_204", "interval": 600, "lazy": true})
	}
	changedURL := originalURL != subURL
	if changedURL {
		nset(p, "path", "./proxy_provider/web-"+sha([]byte(name + "\x00" + subURL))[:24]+".yaml")
	}
	nset(p, "url", subURL)
	nset(p, "interval", interval)
	if existing == "" {
		destination := text(args["destination"])
		var dest *yaml.Node
		for _, g := range groups.Content {
			if nstr(g, "name") == destination && nstr(g, "type") == "select" {
				dest = g
			}
		}
		if dest == nil {
			return fail("请选择现有的手动策略组")
		}
		groupName := "订阅 · " + name
		for _, g := range groups.Content {
			if nstr(g, "name") == groupName {
				return fail("订阅策略组名称冲突")
			}
		}
		g := &yaml.Node{}
		g.Encode(M{"name": groupName, "type": "select", "use": []string{name}})
		groups.Content = append(groups.Content, g)
		edges := stringsOf(named(dest, "proxies"))
		if !has(edges, groupName) {
			edges = append(edges, groupName)
		}
		nset(dest, "proxies", edges)
		for _, g := range groups.Content {
			if nstr(g, "name") == "GLOBAL" && g != dest {
				edges = stringsOf(named(g, "proxies"))
				if !has(edges, groupName) {
					nset(g, "proxies", append(edges, groupName))
				}
			}
		}
	}
	next, e := replaceBlocks(old, root, []string{"proxy-providers", "proxy-groups"})
	if e != nil {
		return fail(e.Error())
	}
	verify := func() error {
		if changedURL {
			if _, err := a.api("PUT", "/providers/proxies/"+url.PathEscape(name), nil); err != nil {
				return err
			}
		}
		until := time.Now().Add(12 * time.Second)
		for {
			p, e := a.api("GET", "/providers/proxies/"+url.PathEscape(name), nil)
			if e == nil && len(arr(p["proxies"])) > 0 {
				return nil
			}
			if time.Now().After(until) {
				return errors.New("订阅未加载节点")
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
	if e = a.apply(old, next, verify); e != nil {
		return fail(e.Error())
	}
	if existing != "" {
		return success("订阅已保存并校验；节点名称若随订阅变化，请核对策略组选择")
	}
	return success("订阅已保存并校验，原节点选择保持不变；可在策略组中自行切换")
}
func (a *App) deleteSubscription(args M) M {
	old, root, e := a.config()
	if e != nil {
		return fail(e.Error())
	}
	if text(args["revision"]) != sha(old) {
		return fail("配置已变化，请刷新后重试")
	}
	name := text(args["name"])
	pp := named(root, "proxy-providers")
	if pp == nil || named(pp, name) == nil {
		return fail("订阅不存在")
	}
	runtime, e := a.api("GET", "/proxies", nil)
	if e != nil {
		return fail("需要 Clash 运行时确认当前节点，未删除")
	}
	provider, e := a.api("GET", "/providers/proxies/"+url.PathEscape(name), nil)
	if e != nil {
		return fail("无法确认订阅节点，未删除")
	}
	leaves := map[string]bool{}
	for _, v := range arr(provider["proxies"]) {
		leaves[text(obj(v)["name"])] = true
	}
	groups := named(root, "proxy-groups")
	if groups == nil {
		return fail("策略组结构无效")
	}
	removed := map[string]bool{}
	for _, g := range groups.Content {
		use := stringsOf(named(g, "use"))
		filtered := []string{}
		for _, v := range use {
			if v != name {
				filtered = append(filtered, v)
			}
		}
		if len(filtered) != len(use) {
			nset(g, "use", filtered)
			if len(filtered) == 0 && len(stringsOf(named(g, "proxies"))) == 0 {
				removed[nstr(g, "name")] = true
			}
		}
	}
	for groupName, v := range obj(runtime["proxies"]) {
		selected := text(obj(v)["now"])
		if removed[selected] || (leaves[selected] && !removed[groupName]) {
			return fail("该订阅仍被策略组选中，请先切换到其他节点")
		}
	}
	for _, rule := range stringsOf(named(root, "rules")) {
		for n := range removed {
			parts := strings.Split(rule, ",")
			for _, part := range parts[1:] {
				if part == n {
					return fail("分流规则仍引用此订阅策略组，请先调整规则")
				}
			}
		}
	}
	kept := []*yaml.Node{}
	for _, g := range groups.Content {
		if removed[nstr(g, "name")] {
			continue
		}
		edges := stringsOf(named(g, "proxies"))
		filtered := []string{}
		for _, v := range edges {
			if !removed[v] {
				filtered = append(filtered, v)
			}
		}
		if len(filtered) != len(edges) {
			nset(g, "proxies", filtered)
		}
		kept = append(kept, g)
	}
	groups.Content = kept
	ndel(pp, name)
	next, e := replaceBlocks(old, root, []string{"proxy-providers", "proxy-groups"})
	if e != nil {
		return fail(e.Error())
	}
	if e = a.apply(old, next, nil); e != nil {
		return fail(e.Error())
	}
	return success("订阅已删除，配置已验证；最近的原配置保留在设备本机")
}
func (a *App) tailscaleState() M {
	st, e := a.ts("GET", "status", nil)
	if e != nil {
		if _, sockErr := os.Stat(a.tsSock); errors.Is(sockErr, os.ErrNotExist) {
			if info, stErr := os.Stat(filepath.Join(a.dataBaseDir(), "tailscale", "tailscaled.state")); stErr == nil && info.Size() > 0 {
				out := success("")
				out["status"] = "Stopped"
				out["daemon_stopped"] = true
				out["health"] = []string{"后台服务已暂停以省电；开启「私网组网开关」时自动启动"}
				out["ips"] = []string{}
				out["prefs"] = M{"WantRunning": false}
				out["peers"] = []any{}
				return out
			}
		}
		return fail(e.Error())
	}
	prefs, e := a.ts("GET", "prefs", nil)
	if e != nil {
		return fail(e.Error())
	}
	out := success("")
	out["status"] = st["BackendState"]
	out["version"] = st["Version"]
	out["health"] = st["Health"]
	out["ips"] = st["TailscaleIPs"]
	self := obj(st["Self"])
	out["hostname"] = self["HostName"]
	out["dns_name"] = self["DNSName"]
	out["key_expiry"] = self["KeyExpiry"]
	out["tailnet"] = obj(st["CurrentTailnet"])["Name"]
	filtered := M{}
	for _, k := range []string{"Hostname", "RouteAll", "CorpDNS", "ShieldsUp", "WantRunning", "AdvertiseRoutes", "ExitNodeID", "ExitNodeAllowLANAccess"} {
		filtered[k] = prefs[k]
	}
	out["prefs"] = filtered
	peers := []any{}
	pmap := obj(st["Peer"])
	for _, k := range names(pmap) {
		p := obj(pmap[k])
		peers = append(peers, M{"name": p["HostName"], "dns_name": p["DNSName"], "ips": p["TailscaleIPs"], "os": p["OS"], "online": p["Online"], "active": p["Active"], "exit_node": p["ExitNodeOption"], "last_seen": p["LastSeen"], "relay": p["Relay"], "direct": text(p["CurAddr"]) != "", "rx": p["RxBytes"], "tx": p["TxBytes"], "routes": p["PrimaryRoutes"]})
	}
	out["peers"] = peers
	return out
}
func parseRoutes(s string) ([]string, error) {
	result := []string{}
	for _, v := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' || r == ' ' }) {
		p, e := netip.ParsePrefix(v)
		if e != nil || p.Bits() == 0 || p.Addr().IsLoopback() || p.Addr().IsMulticast() || p.Addr().IsUnspecified() {
			return nil, errors.New("请填写合法的内网 CIDR；出口节点请使用专用开关")
		}
		canonical := p.Masked().String()
		if !has(result, canonical) {
			result = append(result, canonical)
		}
	}
	if len(result) > 16 {
		return nil, errors.New("最多发布 16 个子网")
	}
	sort.Strings(result)
	return result, nil
}
func (a *App) tailscaleSet(action string, args M) M {
	prefs, e := a.ts("GET", "prefs", nil)
	if e != nil {
		return fail(e.Error())
	}
	patch, restore := M{}, M{}
	keys := []string{}
	if action == "web.tailscale.hostname" {
		name := text(args["hostname"])
		if len(name) < 1 || len(name) > 63 || strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") {
			return fail("主机名须为 1–63 位字母、数字或连字符")
		}
		for _, r := range name {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return fail("主机名包含不支持的字符")
			}
		}
		patch["Hostname"] = name
		keys = append(keys, "Hostname")
	} else if action == "web.tailscale.routes" {
		if _, e = os.Stat("/sys/class/net/tailscale0"); e != nil {
			return fail("请先使用 TUN 转发模式")
		}
		routes, e := parseRoutes(text(args["routes"]))
		if e != nil {
			return fail(e.Error())
		}
		for _, v := range arr(prefs["AdvertiseRoutes"]) {
			if text(v) == "0.0.0.0/0" || text(v) == "::/0" {
				routes = append(routes, text(v))
			}
		}
		patch["AdvertiseRoutes"] = routes
		keys = append(keys, "AdvertiseRoutes")
	} else {
		return fail("不支持的偏好修改")
	}
	for _, k := range keys {
		patch[k+"Set"] = true
		restore[k] = prefs[k]
		restore[k+"Set"] = true
	}
	if _, e = a.ts("PATCH", "prefs", patch); e != nil {
		return fail(e.Error())
	}
	after, e := a.ts("GET", "prefs", nil)
	verified := e == nil
	for _, k := range keys {
		want, _ := json.Marshal(patch[k])
		got, _ := json.Marshal(after[k])
		if !bytes.Equal(want, got) {
			verified = false
		}
	}
	if !verified {
		_, e = a.ts("PATCH", "prefs", restore)
		if e != nil {
			return fail("偏好回读不一致，回退未确认，请检查组网")
		}
		return fail("偏好回读不一致，已请求恢复原设置")
	}
	return success("Tailscale 设置已保存并回读；新增子网仍需管理后台批准和访问规则允许")
}
func (a *App) dispatch(r Request) M {
	switch r.Action {
	case "web.network.state":
		return a.networkState()
	case "web.network.save":
		return a.saveNetwork(r.Args)
	case "web.clash.state":
		return a.clashState()
	case "web.clash.diagnose":
		return a.clashDiagnose()
	case "web.clash.direct_mirror":
		return a.directMirror()
	case "web.clash.select":
		return a.selectProxy(r.Args)
	case "web.clash.favorite":
		return a.toggleFavorite(r.Args)
	case "web.clash.mode":
		return a.setMode(r.Args)
	case "web.clash.autoselect":
		return a.setAutoSelect(r.Args)
	case "web.clash.subscription_save":
		return a.saveSubscription(r.Args)
	case "web.clash.subscription_delete":
		return a.deleteSubscription(r.Args)
	case "web.clash.connection_close":
		id := text(r.Args["id"])
		if len(id) != 36 {
			return fail("连接 ID 无效")
		}
		for _, c := range id {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c == '-') {
				return fail("连接 ID 无效")
			}
		}
		_, e := a.api("DELETE", "/connections/"+id, nil)
		if e != nil {
			return fail(e.Error())
		}
		return success("该连接已关闭")
	case "web.tailscale.state":
		return a.tailscaleState()
	case "web.tailscale.hostname", "web.tailscale.routes":
		return a.tailscaleSet(r.Action, r.Args)
	case "web.tailscale.netcheck":
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, "/data/tailscale/bin/tailscale", "--socket=/tmp/tailscale/tailscaled.sock", "netcheck", "--format=json")
		b, e := c.Output()
		if e != nil || len(b) > 65536 {
			return fail("Tailscale 网络诊断未完成")
		}
		var d M
		if json.Unmarshal(b, &d) != nil {
			return fail("网络诊断响应无法解析")
		}
		out := success("网络诊断完成")
		lines := []string{}
		for _, k := range []string{"UDP", "IPv4", "IPv6", "MappingVariesByDestIP", "HairPinning", "UPnP", "PMP", "PCP", "PreferredDERP"} {
			if v, ok := d[k]; ok {
				lines = append(lines, fmt.Sprintf("%s: %v", k, v))
			}
		}
		out["report"] = M{"title": "Tailscale 网络诊断", "lines": lines}
		return out
	case "web.update.state", "update.state":
		return a.updateState()
	case "web.update.config", "update.config":
		return a.updateConfigSave(r.Args)
	case "web.update.check", "update.check":
		return a.updateCheck(r.Args)
	case "web.update.apply", "update.apply":
		return a.updateApply(r.Args, false)
	case "web.update.tick", "update.tick":
		return a.updateApply(r.Args, true)
	case "web.update.rollback", "update.rollback":
		return a.updateRollback(r.Args)
	case "web.update.qualification", "update.qualification":
		return a.updateQualification()
	}
	return fail("不支持的网页操作")
}
func main() {
	if len(os.Args) >= 2 && os.Args[1] == "--manifest-tool" {
		os.Exit(runManifestTool(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "--reconcile-web" {
		os.Exit(runReconcileWeb(os.Args[2:]))
	}
	result := func() M {
		dataRoot := "/data"
		tmpRoot := "/tmp"
		if len(os.Args) == 3 && os.Args[1] == "--test-root" && os.Args[2] != "" {
			dataRoot = filepath.Join(os.Args[2], "data")
			tmpRoot = filepath.Join(os.Args[2], "tmp")
			_ = os.MkdirAll(tmpRoot, 0700)
		} else if len(os.Args) != 1 {
			return fail("仅支持标准输入请求")
		}
		b, e := io.ReadAll(io.LimitReader(os.Stdin, 16385))
		if e != nil || len(b) > 16384 {
			return fail("请求过大")
		}
		var r Request
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if dec.Decode(&r) != nil || r.Args == nil {
			return fail("请求格式无效")
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			return fail("请求格式无效")
		}
		read := r.Action == "web.clash.state" || r.Action == "web.clash.diagnose" || r.Action == "web.tailscale.state" || r.Action == "web.tailscale.netcheck" || r.Action == "web.network.state" || strings.HasPrefix(r.Action, "web.update.") || strings.HasPrefix(r.Action, "update.")
		if !read {
			f, e := os.OpenFile(filepath.Join(tmpRoot, "u60-control.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
			if e != nil {
				return fail("控制锁不可用")
			}
			defer f.Close()
			end := time.Now().Add(3 * time.Second)
			for syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
				if time.Now().After(end) {
					return fail("另一个设置正在执行，请稍后重试")
				}
				time.Sleep(50 * time.Millisecond)
			}
			defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
			if _, e = os.Stat(filepath.Join(tmpRoot, "u60-standby", "active")); e == nil {
				return fail("正在恢复休眠前的服务，请稍后重试")
			}
		}
		a := &App{
			dataRoot: dataRoot,
			tmpRoot:  tmpRoot,
			root:     filepath.Join(dataRoot, "u60-clash"),
			panelDir: filepath.Join(dataRoot, "u60-panel"),
			tsSock:   filepath.Join(tmpRoot, "tailscale", "tailscaled.sock"),
			http:     &http.Client{Timeout: 15 * time.Second},
		}
		a.validate = func(path string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			c := exec.CommandContext(ctx, filepath.Join(a.root, "mihomo"), "-t", "-d", a.root, "-f", path)
			c.Stdout = io.Discard
			c.Stderr = io.Discard
			return c.Run()
		}
		a.reload = func() error {
			_, e := a.api("PUT", "/configs?force=true", M{"path": filepath.Join(a.root, "config.yaml")})
			return e
		}
		return a.dispatch(r)
	}()
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(true)
	enc.Encode(result)
}
