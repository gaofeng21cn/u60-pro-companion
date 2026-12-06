#ifndef PANEL_UPDATE_H
#define PANEL_UPDATE_H
/* Online engine-slot update bridge for the 320x480 screen and state snapshots.
 * Routine state reads consume the cached 0600 JSON snapshot written by the Go
 * updater (0 forks per 10s poll); mutations delegate to panel-web-control. */

static cJSON *update_call_controller(const char *action, const cJSON *args) {
 cJSON *req = cJSON_CreateObject();
 cJSON_AddStringToObject(req, "action", action);
 cJSON_AddItemToObject(req, "args", args ? cJSON_Duplicate(args, 1) : cJSON_CreateObject());
 char *wire = cJSON_PrintUnformatted(req);
 cJSON_Delete(req);
 if (!wire) return reply(0, "内存不足");
 char out[131072] = {0};
 char *av[] = {"panel-web-control", NULL};
 int ok = run_cmd("/data/u60-panel/panel-web-control", av, wire, out, sizeof(out));
 memset(wire, 0, strlen(wire));
 free(wire);
 cJSON *res = cJSON_Parse(out);
 if (cJSON_IsObject(res) && cJSON_IsBool(jget(res, "ok")) && (!cJSON_IsTrue(jget(res, "ok")) || ok))
  return res;
 cJSON_Delete(res);
 return reply(0, "在线更新控制器暂未就绪");
}

static cJSON *update_status_read(void) {
 if (fixture) {
  cJSON *v = jget(fixture, "update.status");
  return v ? cJSON_Duplicate(v, 1) : cJSON_Parse("{\"ok\":false}");
 }
 FILE *f = fopen("/data/u60-runtime/state/screen-snapshot.json", "rb");
 if (f) {
  char buf[65536];
  size_t n = fread(buf, 1, sizeof(buf) - 1, f);
  fclose(f);
  buf[n] = 0;
  cJSON *cached = cJSON_Parse(buf);
  if (cJSON_IsObject(cached) && cJSON_IsTrue(jget(cached, "ok"))) return cached;
  cJSON_Delete(cached);
 }
 if (access("/data/u60-panel/panel-web-control", X_OK) == 0)
  return update_call_controller("update.state", NULL);
 return cJSON_Parse("{\"ok\":false,\"channel\":\"stable\",\"policy\":\"smart\",\"available_count\":0,\"slots\":[]}");
}

static const char *update_channel_zh(const char *ch) {
 return !strcmp(ch, "canary") ? "先行通道 (Canary)" : "稳定通道 (Stable)";
}

static const char *update_policy_zh(const char *p) {
 if (!strcmp(p, "wifi_only")) return "仅 Wi-Fi 自动";
 if (!strcmp(p, "manual")) return "仅手动确认";
 return "智能省流";
}

static void update_sections(cJSON *root) {
 cJSON *s = section(root, "update", "系统更新");
 cJSON *st = update_status_read();
 cJSON *data = jget(root, "data");
 cJSON_AddItemToObject(data, "update", cJSON_Duplicate(st, 1));

 int ready = cJSON_IsTrue(jget(st, "ok"));
 int avail = cJSON_IsNumber(jget(st, "available_count")) ? jget(st, "available_count")->valueint : 0;
 double dl_bytes = cJSON_IsNumber(jget(st, "download_bytes")) ? jget(st, "download_bytes")->valuedouble : 0;
 int metered = cJSON_IsTrue(jget(st, "metered"));
 int rb_ready = cJSON_IsTrue(jget(st, "rollback_ready"));
 const char *channel = *jstr(st, "channel") ? jstr(st, "channel") : "stable";
 const char *policy = *jstr(st, "policy") ? jstr(st, "policy") : "smart";
 const char *mirror = jstr(st, "mirror_base");

 char check_val[96];
 if (avail > 0) snprintf(check_val, sizeof(check_val), "发现 %d 项更新 · %.1f MiB", avail, dl_bytes / (1024.0 * 1024.0));
 else if (*jstr(st, "last_check_error")) snprintf(check_val, sizeof(check_val), "上次检查失败 · 点击重试");
 else if (cJSON_IsNumber(jget(st, "last_checked_at")) && jget(st, "last_checked_at")->valuedouble > 0) snprintf(check_val, sizeof(check_val), "已是通道最新");
 else snprintf(check_val, sizeof(check_val), "点击检查签名清单");

 cJSON *chk = item(s, "update.check", "检查通道更新", "action", check_val, "update.check", 1, "执行 Ed25519 公钥离线验签与 ETag 零流量比对");
 cJSON_ReplaceItemInObject(chk, "confirm", cJSON_CreateBool(0));

 char apply_val[96];
 if (avail > 0) snprintf(apply_val, sizeof(apply_val), metered ? "蜂窝确认后热更 (%d 项)" : "立即热更 (%d 项)", avail);
 else snprintf(apply_val, sizeof(apply_val), "暂无待更新项");
 cJSON *ap = item(s, "update.apply", "一键引擎热更", "choice", apply_val, "update.apply", ready && avail > 0,
  "原子切换软链槽位并执行 15 秒健康探针；若异常自动切回上一代并隔离");
 if (avail > 0) {
  choice(ap, "应用全部可用更新", "target", "all");
  choice(ap, "仅更新伴侣壳与网页（不断网）", "target", "companion");
  choice(ap, "仅热刷分流规则包（零断连）", "target", "rules");
  cJSON *ch_arr = jget(ap, "choices"), *ch_entry;
  cJSON_ArrayForEach(ch_entry, ch_arr) {
   cJSON *ca = jget(ch_entry, "args");
   if (ca) cJSON_AddBoolToObject(ca, "confirm_metered", 1);
  }
 }

 cJSON *ch_item = item(s, "update.channel", "订阅通道", "choice", update_channel_zh(channel), "update.config", 1,
  "稳定通道经实机回执晋升；先行通道可第一时间体验新特性与引擎");
 choice(ch_item, "稳定通道 (Stable)", "channel", "stable");
 choice(ch_item, "先行通道 (Canary)", "channel", "canary");

 cJSON *slots_arr = jget(st, "slots");
 int slot_count = cJSON_GetArraySize(slots_arr);
 char slot_summary[96];
 snprintf(slot_summary, sizeof(slot_summary), "%d 个槽位 · %s", slot_count > 0 ? slot_count : 5, rb_ready ? "可一键回退" : "运行平稳");
 cJSON *sub = section(root, "update-slots", "引擎槽与回滚");
 cJSON_AddStringToObject(sub, "parent", "update");
 cJSON *nav = item(s, "update.slots", "引擎槽与回滚", "navigation", slot_summary, NULL, 1, NULL);
 cJSON_AddStringToObject(nav, "section", "update-slots");

 cJSON *pol_item = item(s, "update.policy", "蜂窝流量保护", "choice", update_policy_zh(policy), "update.config", 1,
  "智能省流在蜂窝下仅允许小体积伴侣与规则更新，拦截大体积引擎自动下载");
 cJSON_ReplaceItemInObject(pol_item, "confirm", cJSON_CreateBool(0));
 choice(pol_item, "智能省流", "policy", "smart");
 choice(pol_item, "仅 Wi-Fi 自动", "policy", "wifi_only");
 choice(pol_item, "仅手动确认", "policy", "manual");

 cJSON *mp = item(s, "update.mirror_preset", "快捷镜像源", "choice",
  !strcmp(mirror, "https://dl.medopl.com") ? "OPL 香港镜像" : (*mirror ? "已自定义地址" : "点击快捷选择"),
  "update.config", 1, "一键填入香港边缘加速镜像，或清除以使用自定义清单/离线包");
 cJSON_ReplaceItemInObject(mp, "confirm", cJSON_CreateBool(0));
 choice(mp, "OPL 香港边缘镜像 (dl.medopl.com)", "mirror_base", "https://dl.medopl.com");
 choice(mp, "清除边缘镜像（离线/清单源）", "mirror_base", "");

 cJSON *mir = item(s, "update.mirror", "自定义镜像源", "form", *mirror ? mirror : "未设置（使用清单源）", "update.config", 1,
  "手动填写 HTTPS 边缘缓存根地址（留空清除）；支持断连时经本机 Mihomo 自动回退");
 field(mir, "mirror_base", "HTTPS 镜像根地址", mirror, "text", 0);

 char detail[4096];
 snprintf(detail, sizeof(detail),
  "当前通道：%s\n流量策略：%s（当前链路：%s）\n固件门禁：%s · %s · ABI v%d\n远端快照：%s\n最近下载路由：%s\n上次应用：%s\n上次回滚：%s\n检查状态：%s",
  update_channel_zh(channel),
  update_policy_zh(policy),
  metered ? "蜂窝计费网络" : "Wi-Fi 接力 / 有线 WAN",
  *jstr(st, "firmware") ? jstr(st, "firmware") : "未知",
  *jstr(st, "kernel") ? jstr(st, "kernel") : "未知",
  cJSON_IsNumber(jget(st, "boot_abi")) ? jget(st, "boot_abi")->valueint : 1,
  *jstr(st, "snapshot_id") ? jstr(st, "snapshot_id") : "尚未拉取",
  *jstr(st, "last_route_used") ? jstr(st, "last_route_used") : "无",
  *jstr(st, "last_applied_summary") ? jstr(st, "last_applied_summary") : "尚无在线热更记录",
  *jstr(st, "last_rollback_reason") ? jstr(st, "last_rollback_reason") : "无回滚记录",
  *jstr(st, "last_check_error") ? jstr(st, "last_check_error") : "正常");
 cJSON *rep = item(s, "update.report", "热更与自愈记录", "report", *jstr(st, "snapshot_id") ? jstr(st, "snapshot_id") : "查看详情", NULL, 1, NULL);
 cJSON_AddStringToObject(rep, "detail", detail);

 /* Populate child section update-slots */
 cJSON *rb = item(sub, "rollback.exec", "回退至上一稳定槽", "choice", rb_ready ? "选择要回退的组件" : "暂无上一代槽位", "update.rollback", rb_ready,
  "立即将软链原子切回 previous 槽并重启对应服务，不改动任何用户配置");
 if (rb_ready) choice(rb, "回退全部可回退槽位", "target", "all");

 cJSON *slot;
 cJSON_ArrayForEach(slot, slots_arr) {
  const char *sid = jstr(slot, "id");
  const char *slabel = *jstr(slot, "label") ? jstr(slot, "label") : sid;
  const char *cur = jstr(slot, "current");
  const char *prev = jstr(slot, "previous");
  const char *cand = jstr(slot, "candidate");
  const char *qerr = jstr(slot, "quarantined_error");
  int slot_rb = cJSON_IsTrue(jget(slot, "rollback_ready"));
  int slot_up = cJSON_IsTrue(jget(slot, "updatable"));
  if (rb_ready && slot_rb) choice(rb, slabel, "target", sid);

  char sv[128], sdetail[512];
  if (*qerr) snprintf(sv, sizeof(sv), "%s · 已隔离候选", cur);
  else if (slot_up && *cand) snprintf(sv, sizeof(sv), "%s → %s", cur, cand);
  else snprintf(sv, sizeof(sv), "%s", *cur ? cur : "未建槽");

  snprintf(sdetail, sizeof(sdetail), "组件：%s (%s)\n当前激活：%s\n上一代回退槽：%s\n通道候选版本：%s\n隔离原因：%s",
   slabel, jstr(slot, "plane"), *cur ? cur : "未建槽", *prev ? prev : "无", *cand ? cand : "无", *qerr ? qerr : "无");
  cJSON *si = item(sub, sid, slabel, "report", sv, NULL, 1, NULL);
  cJSON_AddStringToObject(si, "detail", sdetail);
 }
 cJSON_Delete(st);
}

static cJSON *update_action(const char *action, const cJSON *args) {
 if (strncmp(action, "update.", 7) != 0) return NULL;
 const char *allowed[] = {"update.state", "update.config", "update.check", "update.apply", "update.rollback", "update.qualification"};
 int valid = 0;
 for (size_t i = 0; i < sizeof(allowed) / sizeof(allowed[0]); i++) {
  if (!strcmp(action, allowed[i])) { valid = 1; break; }
 }
 if (!valid) return reply(0, "不支持的在线更新操作");
 if (fixture) {
  if (!strcmp(action, "update.state")) return update_status_read();
  fixture_write_count++;
  if (cJSON_IsTrue(jget(fixture, "reject_writes"))) return reply(0, "测试：更新请求被拒绝");
  return reply(1, "测试：在线更新操作已提交");
 }
 return update_call_controller(action, args);
}
#endif
