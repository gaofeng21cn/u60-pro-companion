// Headless render of the enhanced Clash page: no browser, no network, stubbed API.
const assert = require('assert');
const model = require('../web/factory/u60-web-model.js');

function makeEl(tag, cls) {
  const e = { tag, cls: cls || '', kids: [], attrs: {}, handlers: {}, value: '', _text: '' };
  Object.defineProperty(e, 'length', { get: () => e.kids.length });
  e.append = function () { for (const child of arguments) if (child != null) e.kids.push(child); return e; };
  e.addClass = function (c) { e.cls = (e.cls + ' ' + c).trim(); return e; };
  e.toggleClass = function (c, on) { if (on !== false) e.addClass(c); return e; };
  e.text = function (v) { if (v === undefined) return e._text; e._text = String(v); return e; };
  e.val = function (v) { if (v === undefined) return e.value; e.value = v; return e; };
  e.attr = function (a, b) {
    if (typeof a === 'object') Object.assign(e.attrs, a);
    else if (b === undefined) return e.attrs[a];
    else e.attrs[a] = b;
    return e;
  };
  e.on = function (name, fn) { e.handlers[name] = fn; return e; };
  e.empty = function () { e.kids.length = 0; return e; };
  e.appendTo = function (parent) { parent.append(e); return e; };
  e.prepend = function (child) { e.kids.unshift(child); return e; };
  e.children = function () { return e; };
  e.each = function (fn) { e.kids.forEach((c, i) => fn.call(c, i, c)); return e; };
  e.find = function () { return makeEl('matches'); };
  e.prop = function (key,value) { e[key]=value; return e; };
  e.filter = function () { return e; };
  return e;
}

const $ = (arg) => (typeof arg === 'string' && arg.startsWith('<') ? makeEl(arg.slice(1, -1)) : arg);
let advanced = null;
global.define = (deps, factory) => { advanced = factory($, model); };
require('../web/factory/u60-web-advanced.js');

function texts(node, out = []) {
  if (!node || typeof node !== 'object') return out;
  if (node._text) out.push(node._text);
  (node.kids || []).forEach((c) => texts(c, out));
  return out;
}

function findButton(node, label) {
  let hit = null;
  (function walk(n) {
    if (!n || typeof n !== 'object') return;
    if (n.tag === 'button' && n._text === label) hit = hit || n;
    (n.kids || []).forEach(walk);
  })(node);
  return hit;
}

const base = {
  revision: 'rev', mode: 'rule', online: true, core_online: true, takeover: true, profile: 'clash',
  release: 'u60-pro-B31-20260924-072501',
  active_group: '订阅 · 示例', active_path: ['选择节点', '订阅 · 示例'], active_node: '示例节点 A01',
  verdict: 'takeover', verdict_text: '规则代理已接管 IPv4 TCP 与 DNS', active_path_label: '默认代理路径',
  coverage_checked: true, coverage_tcp: true, coverage_dns: true,
  providers: [{
    name: '示例订阅', host: 'provider.invalid', interval: 3600, count: 30,
    updated: '2026-09-23T23:32:17Z',
    usage: { Total: 10995116277760, Upload: 228719654416, Download: 661701784348, Expire: 1900000000 },
  }],
  groups: [
    { name: '选择节点', type: 'Selector', selected: '订阅 · 示例', nodes: ['订阅 · 示例'], selectable_nodes: [] },
    { name: '订阅 · 示例', type: 'Selector', selected: '示例节点 A01', nodes: ['示例节点 A01', '示例节点 B02', 'DIRECT'], selectable_nodes: ['示例节点 A01', '示例节点 B02'] },
  ],
  destination_groups: ['选择节点'], rules: [], local_rules: [], connections: [], connection_count: 0,
};

const opened = [];
const api = { open: (item) => opened.push(item), call: () => Promise.resolve({}), status: () => {}, refresh: () => {} };

function subtabButton(label) {
  return findButton(advanced.render('clash', base, api), label);
}
const view = texts(advanced.render('clash', base, api)).join('\n');
for (const want of [
  'Mihomo 核心', '运行中',
  '规则代理已接管 IPv4 TCP 与 DNS',
  '转发规则', 'TCP 已生效', 'DNS 已生效',
  '规则分流',
  '默认代理路径', 'MATCH → 选择节点 → 订阅 · 示例 → 示例节点 A01',
  'UDP 443 被拒绝',
]) {
  assert(view.includes(want), `missing ${want} in\n${view}`);
}
assert(view.indexOf('当前节点\n') < view.indexOf('其他节点'), 'current node precedes the rest of the list');
subtabButton('订阅').handlers.click();
const subs = texts(advanced.render('clash', base, api)).join('\n');
for (const want of ['30 个节点', 'provider.invalid', '到期', '用量']) {
  assert(subs.includes(want), `missing ${want} in\n${subs}`);
}

subtabButton('连接与诊断').handlers.click();
const diagnosticsView=texts(advanced.render('clash',base,api)).join('\n');
for(const want of ['版本与验证范围','u60-pro-B31-20260924-072501','B31 已验证：2.4GHz 中继'])assert(diagnosticsView.includes(want));
assert(diagnosticsView.includes('当前没有连接记录'));
assert.strictEqual(findButton(advanced.render('clash',base,api),'断开全部连接').disabled,true);
const diagnose = findButton(advanced.render('clash', base, api), '代理覆盖自检');
assert(diagnose, 'diagnose button missing');
diagnose.handlers.click();
assert.deepStrictEqual(opened.pop(), { label: '代理覆盖自检', type: 'action', action: 'web.clash.diagnose', args: {}, confirm: false, enabled: true });

const direct = texts(advanced.render('clash', Object.assign({}, base, { verdict: 'direct', verdict_text: '未启用代理，当前直连', takeover: false, profile: 'direct', active_path: [], active_node: '', core_online: false, online: false }), api)).join('\n');
assert(direct.includes('未运行'), direct);
assert(direct.includes('未启用代理，当前直连'), direct);

const partial = texts(advanced.render('clash', Object.assign({}, base, { verdict: 'partial', verdict_text: '转发不完整：TCP 或 DNS 未生效', coverage_dns: false }), api)).join('\n');
assert(partial.includes('转发不完整'), partial);
assert(partial.includes('DNS 未生效'), partial);
assert(partial.includes('客户端可能直接暴露'), partial);

subtabButton('订阅').handlers.click();
const stale = texts(advanced.render('clash', Object.assign({}, base, {
  providers: [Object.assign({}, base.providers[0], { updated: '2020-01-01T00:00:00Z' })],
}), api)).join('\n');
assert(stale.includes('已超过两个更新周期'), stale);

subtabButton('节点').handlers.click();
const withPrefs = Object.assign({}, base, {
  prefs: { favorites: ['示例节点 A01'], recents: ['示例节点 B02', '示例节点 A01'], delays: { '示例节点 A01': { ms: 82, at: 1 } } },
});
const prefView = texts(advanced.render('clash', withPrefs, api)).join('\n');
for (const want of ['收藏', '最近使用', '82 ms', '使用', '延迟']) {
  assert(prefView.includes(want), `missing ${want} in\n${prefView}`);
}
const fav = findButton(advanced.render('clash', withPrefs, api), '取消收藏');
assert(fav, 'favorite toggle missing for an already-favorited node');
fav.handlers.click();
assert.deepStrictEqual(opened.pop(), { label: '取消收藏 示例节点 A01', type: 'action', action: 'web.clash.favorite', args: { name: '示例节点 A01' }, confirm: false, enabled: true });

// Auto-select: offer enable per provider, or disable when a url-test group exists.
const enableAuto = findButton(advanced.render('clash', base, api), '对「示例订阅」启用');
assert(enableAuto, 'auto-select enable button missing');
enableAuto.handlers.click();
assert.deepStrictEqual(opened.pop(), { label: '启用自动选择', type: 'action', action: 'web.clash.autoselect', args: { group: '自动选择', provider: '示例订阅', enabled: true }, confirm: true, enabled: true });
const autoBase = Object.assign({}, base, { groups: base.groups.concat([{ name: '自动选择', type: 'URLTest', selected: '示例节点 A01', nodes: [], selectable_nodes: [] }]) });
const disableAuto = findButton(advanced.render('clash', autoBase, api), '关闭自动选择');
assert(disableAuto, 'auto-select disable button missing');
disableAuto.handlers.click();
assert.deepStrictEqual(opened.pop(), { label: '关闭自动选择', type: 'action', action: 'web.clash.autoselect', args: { group: '自动选择', enabled: false }, confirm: true, enabled: true });

assert.strictEqual(advanced.intervalFor('clash'), 20000, 'non-connections views keep the slow interval');
subtabButton('连接与诊断').handlers.click();
advanced.render('clash', base, api);
assert.strictEqual(advanced.intervalFor('clash'), 5000, 'connections view polls faster');
subtabButton('节点').handlers.click();

subtabButton('分流规则').handlers.click();
const rulesWithMirror = advanced.render('clash', Object.assign({}, base, { mirror_host: 'dl.example.org', mirror_domain: 'example.org' }), api);
const directMirrorBtn = findButton(rulesWithMirror, '一键直连镜像源');
assert(directMirrorBtn, 'direct mirror button missing');
directMirrorBtn.handlers.click();
const dmAction = opened.pop();
assert.strictEqual(dmAction.action, 'web.clash.direct_mirror');
assert.strictEqual(dmAction.type, 'action');
assert.strictEqual(dmAction.confirm, true);
assert.strictEqual(dmAction.enabled, true);
assert.deepStrictEqual(dmAction.args, {});
assert(dmAction.reason && dmAction.reason.includes('dl.example.org'));
const rulesNoMirror = advanced.render('clash', base, api);
assert.strictEqual(findButton(rulesNoMirror, '一键直连镜像源'), null);
subtabButton('节点').handlers.click();

// Mode actions retain confirmation; selected mode cannot be submitted again.
const modes=advanced.render('clash',base,api);
assert.strictEqual(findButton(modes,'规则分流 · 当前').disabled,true);
findButton(modes,'全局代理').handlers.click();
const mode=opened.pop();assert.strictEqual(mode.action,'web.clash.mode');assert.strictEqual(mode.confirm,true);assert.deepStrictEqual(mode.args,{mode:'global'});
function allNodes(node){return [node,...(node.kids||[]).flatMap(allNodes)];}
const many=Object.assign({},base,{groups:[{name:'Many',type:'Selector',selected:'Node 00',nodes:Array.from({length:40},(_,i)=>'Node '+String(i).padStart(2,'0'))}],active_group:'Many',active_node:'Node 00',prefs:{favorites:['Node 02'],recents:['Node 03']}});
const manyView=advanced.render('clash',many,api);
const rows=()=>allNodes(manyView).filter(n=>n.cls.split(' ').includes('u60-node-row'));
assert.strictEqual(rows().length,15,'current, favorite, recent and first twelve other nodes');
findButton(manyView,'再显示 12 个节点').handlers.click();assert.strictEqual(rows().length,27);
assert.strictEqual(allNodes(advanced.render('clash',many,api)).filter(n=>n.cls.split(' ').includes('u60-node-row')).length,27,'background render retains expanded node count');
const search=allNodes(manyView).find(n=>n.attrs['aria-label']==='搜索节点');search.handlers.input.call({value:'Node 39'});assert.strictEqual(rows().length,1);assert(texts(rows()[0]).includes('Node 39'));
const empty=advanced.render('clash',Object.assign({},base,{providers:[]}),api);findButton(empty,'添加订阅').handlers.click();assert(findButton(empty,'＋ 新增订阅'),'empty-state action reaches the subscription form');
subtabButton('节点').handlers.click();

// Online Update & Multi-Version Engine Slot Center under 'more' tab.
const updateSample = {
  channel: 'stable', policy: 'smart', firmware: 'B31', kernel: '5.15.194-perf', boot_abi: 1,
  metered: true, metered_blocked: true, metered_hint: '当前为蜂窝网络，包含大体积引擎载荷，需手动确认后下载',
  free_bytes: 536870912, available_count: 2, download_bytes: 12582912,
  rollback_ready: true, qualification_ready: true,
  snapshot_id: 'stable-20261205-0.2.5', notes: '新增多版本软链热更与 15s 健康探针',
  last_route_used: 'mirror', last_applied_summary: 'companion 0.2.4→0.2.5',
  slots: [
    { id: 'companion', label: '伴侣与网页壳', plane: 'L2', current: '0.2.4', previous: '0.2.3', candidate: '0.2.5', size_bytes: 2097152, status: 'update_available', updatable: true, rollback_ready: true, quarantined_error: '' },
    { id: 'mihomo', label: 'Mihomo 代理引擎', plane: 'L3', current: '1.19.31', previous: '', candidate: '1.19.32', size_bytes: 10485760, status: 'update_available', updatable: true, rollback_ready: false, quarantined_error: '' },
    { id: 'tailscale', label: 'Tailscale 组网引擎', plane: 'L3', current: '1.102.4', previous: '', candidate: '1.104.0', size_bytes: 28311552, status: 'quarantined', updatable: false, rollback_ready: false, quarantined_error: 'Tailscale 引擎重启未通过' },
  ],
};
const updateViewNode = advanced.render('more', updateSample, api);
const updateText = texts(updateViewNode).join('\n');
for (const want of [
  '在线更新与通道策略', '发现 2 项可用更新', 'Stable 稳定通道',
  '新增多版本软链热更与 15s 健康探针', '当前为蜂窝网络，包含大体积引擎载荷',
  'B31 · 5.15.194-perf · ABI v1', '伴侣与网页壳', 'Mihomo 代理引擎', '自愈隔离原因：Tailscale 引擎重启未通过',
]) {
  assert(updateText.includes(want), `missing ${want} in\n${updateText}`);
}
findButton(updateViewNode, '一键填入香港边缘镜像').handlers.click();
assert.deepStrictEqual(opened.pop(), { label: '使用 OPL 香港边缘镜像', type: 'action', action: 'web.update.config', args: { mirror_base: 'https://dl.medopl.com' }, confirm: false, enabled: true });
const configuredMirrorView = advanced.render('more', Object.assign({}, updateSample, { mirror_base: 'https://dl.medopl.com', default_mirror_base: 'https://dl.medopl.com' }), api);
assert.strictEqual(findButton(configuredMirrorView, '一键填入香港边缘镜像'), null);
assert.strictEqual(findButton(updateViewNode, '稳定通道 · 当前').disabled, true);
findButton(updateViewNode, '先行通道').handlers.click();
assert.deepStrictEqual(opened.pop(), { label: '切换至先行通道', type: 'action', action: 'web.update.config', args: { channel: 'canary' }, confirm: false, enabled: true });
findButton(updateViewNode, '检查通道更新').handlers.click();
assert.deepStrictEqual(opened.pop(), { label: '检查通道更新', type: 'action', action: 'web.update.check', args: {}, confirm: false, enabled: true });
findButton(updateViewNode, '一键应用更新 (2)').handlers.click();
const applyAll = opened.pop();
assert.strictEqual(applyAll.action, 'web.update.apply');
assert.strictEqual(applyAll.confirm, true);
assert.deepStrictEqual(applyAll.args, { target: 'all', confirm_metered: true });
assert.strictEqual(model.confirmationInfo(applyAll, applyAll.args).kind, 'connection');
assert.strictEqual(model.confirmationInfo(applyAll, { target: 'rules' }).kind, 'default');
findButton(updateViewNode, '重试候选').handlers.click();
assert.deepStrictEqual(opened.pop().args, { target: 'tailscale', force: true, confirm_metered: true });
findButton(updateViewNode, '回退上一槽').handlers.click();
assert.deepStrictEqual(opened.pop().args, { target: 'companion' });
findButton(updateViewNode, '导出实机验收回执').handlers.click();
assert.strictEqual(opened.pop().action, 'web.update.qualification');
console.log('web advanced: passed; verdicts, default node view, favorites/recents, auto-select, online update slots, refresh cadence');
