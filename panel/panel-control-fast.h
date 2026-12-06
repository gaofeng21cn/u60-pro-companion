#ifndef PANEL_CONTROL_FAST_H
#define PANEL_CONTROL_FAST_H
/* Zero-fork read fast-paths and single-connection ubus prefetch for 10s state
 * polling. Setters and readback loops never consult cached values. */

#include <dirent.h>
#include <ctype.h>
#include <limits.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <sys/utsname.h>
#include "panel-sha256.h"
#ifndef PATH_MAX
#define PATH_MAX 4096
#endif

#ifdef FAST_TEST_ROOT_VAR
static const char *fast_test_root = "";
static const char *fast_p(char *buf, size_t cap, const char *p) {
 snprintf(buf, cap, "%s%s", fast_test_root, p);
 return buf;
}
#define FAST_PATH(buf, p) fast_p((buf), sizeof(buf), (p))
#else
#define FAST_PATH(buf, p) ((void)(buf), (p))
#endif

struct ubus_memo {
 char key[256];
 int ok;
 cJSON *val;
};
static struct ubus_memo ubus_memos[64];
static int ubus_memo_n;
static int state_cache_active;

static int ubus_is_readonly_call(const char *obj, const char *method) {
 if (!obj || !method) return 0;
 if (!strcmp(method, "wlan_uci_get_section") || !strcmp(method, "list") ||
     !strcmp(method, "nwinfo_get_netinfo") || !strcmp(method, "nwinfo_m_netselect_status") ||
     !strcmp(method, "get_cpu_temp") || !strcmp(method, "get_wwandst") ||
     !strcmp(method, "get_device_info") || !strcmp(method, "get_apn_mode") ||
     !strcmp(method, "getManuApnList") || !strcmp(method, "get_sim_info") ||
     !strcmp(method, "get_systime") || !strcmp(method, "get_systime_mode") ||
     !strcmp(method, "get_sync_state") || !strcmp(method, "zwrt_wms_get_wms_capacity") ||
     !strcmp(method, "get_second_auth_succ_list") || !strcmp(method, "get_second_auth_fail_list") ||
     !strcmp(method, "get_terminal_auth_result") || !strcmp(method, "get_h5url") ||
     !strcmp(method, "get_h5url_uci"))
  return 1;
 if (!strcmp(obj, "zwrt_router.api") &&
     (!strncmp(method, "router_get_", 11) ||
      !strcmp(method, "router_lan_access_list") ||
      !strcmp(method, "router_wireless_access_list")))
  return 1;
 return 0;
}

static void ubus_memo_key(const char *obj, const char *method, const cJSON *args, char *out, size_t cap) {
 char *a = (args && cJSON_IsObject(args) && args->child) ? cJSON_PrintUnformatted(args) : NULL;
 snprintf(out, cap, "%s.%s:%s", obj, method, a ? a : "{}");
 free(a);
}

static int ubus_memo_find(const char *key, cJSON **out) {
 for (int i = 0; i < ubus_memo_n; i++) {
  if (!strcmp(ubus_memos[i].key, key)) {
   *out = (ubus_memos[i].ok && ubus_memos[i].val) ? cJSON_Duplicate(ubus_memos[i].val, 1) : NULL;
   return 1;
  }
 }
 return 0;
}

static void ubus_memo_put(const char *key, int ok, const cJSON *val) {
 for (int i = 0; i < ubus_memo_n; i++) {
  if (!strcmp(ubus_memos[i].key, key)) {
   cJSON_Delete(ubus_memos[i].val);
   ubus_memos[i].ok = ok;
   ubus_memos[i].val = (ok && val) ? cJSON_Duplicate(val, 1) : NULL;
   return;
  }
 }
 if (ubus_memo_n >= (int)(sizeof(ubus_memos) / sizeof(ubus_memos[0]))) return;
 snprintf(ubus_memos[ubus_memo_n].key, sizeof(ubus_memos[0].key), "%s", key);
 ubus_memos[ubus_memo_n].ok = ok;
 ubus_memos[ubus_memo_n].val = (ok && val) ? cJSON_Duplicate(val, 1) : NULL;
 ubus_memo_n++;
}

static void ubus_memo_clear(void) {
 for (int i = 0; i < ubus_memo_n; i++) cJSON_Delete(ubus_memos[i].val);
 memset(ubus_memos, 0, sizeof(ubus_memos));
 ubus_memo_n = 0;
 state_cache_active = 0;
}

static void ubus_batch_push(cJSON *arr, const char *obj, const char *method, cJSON *args_owned) {
 cJSON *it = cJSON_CreateObject();
 cJSON_AddStringToObject(it, "object", obj);
 cJSON_AddStringToObject(it, "method", method);
 cJSON_AddItemToObject(it, "args", args_owned ? args_owned : cJSON_CreateObject());
 cJSON_AddItemToArray(arr, it);
}

static void ubus_prefetch_state(void) {
 char pb[256];
 const char *ubus_bin = FAST_PATH(pb, "/data/u60-panel/panel-ubus");
 if (fixture || access(ubus_bin, X_OK) != 0) return;
 cJSON *req = cJSON_CreateObject(), *batch = cJSON_AddArrayToObject(req, "batch");
 static const char *const wifi_secs[] = {"zte_mbb", "main_2g", "wifi0", "main_5g", "wifi1"};
 for (size_t i = 0; i < sizeof(wifi_secs) / sizeof(wifi_secs[0]); i++) {
  cJSON *a = cJSON_CreateObject();
  cJSON_AddStringToObject(a, "section", wifi_secs[i]);
  ubus_batch_push(batch, "zwrt_wlan", "wlan_uci_get_section", a);
 }
 static const struct { const char *obj, *method; } simple[] = {
  {"zwrt_router.api", "router_get_dhcp_router"},
  {"zwrt_bsp.usb", "list"},
  {"zwrt_router.api", "router_get_wan_mode_para"},
  {"zte_nwinfo_api", "nwinfo_get_netinfo"},
  {"zwrt_bsp.battery", "list"},
  {"zwrt_bsp.thermal", "get_cpu_temp"},
  {"zwrt_router.api", "router_get_user_list_num"},
  {"zwrt_router.api", "router_get_firewall_para"},
  {"zwrt_router.api", "router_get_upnp"},
  {"zwrt_router.api", "router_get_dns_para"},
  {"zwrt_apn_object", "get_apn_mode"},
  {"zwrt_apn_object", "getManuApnList"},
  {"zwrt_zte_mdm.api", "get_sim_info"},
  {"zwrt_router.api", "router_lan_access_list"},
  {"zwrt_sntp", "get_systime"},
  {"zwrt_sntp", "get_systime_mode"},
  {"zwrt_sntp", "get_sync_state"},
  {"zwrt_bsp.charger", "list"},
  {"zwrt_bsp.typec", "list"},
  {"zwrt_wms", "zwrt_wms_get_wms_capacity"},
  {"zte_nwinfo_api", "nwinfo_m_netselect_status"},
  {"zwrt_redirect.api", "get_second_auth_succ_list"},
  {"zwrt_redirect.api", "get_second_auth_fail_list"},
  {"zwrt_wireless_auth.manager", "get_terminal_auth_result"},
  {"zwrt_wireless_auth.manager", "get_h5url"},
  {"zwrt_wireless_auth.manager", "get_h5url_uci"}
 };
 for (size_t i = 0; i < sizeof(simple) / sizeof(simple[0]); i++)
  ubus_batch_push(batch, simple[i].obj, simple[i].method, NULL);

 cJSON *wwan = cJSON_CreateObject();
 cJSON_AddStringToObject(wwan, "source_module", "web");
 cJSON_AddNumberToObject(wwan, "cid", 1);
 cJSON_AddNumberToObject(wwan, "type", 4);
 ubus_batch_push(batch, "zwrt_data", "get_wwandst", wwan);

 static const char *const dev_keys[] = {"quicken_power_on", "power_saver_mode"};
 for (size_t i = 0; i < 2; i++) {
  cJSON *a = cJSON_CreateObject(), *arr = cJSON_AddArrayToObject(a, "deviceInfoList");
  cJSON_AddItemToArray(arr, cJSON_CreateString(dev_keys[i]));
  ubus_batch_push(batch, "zwrt_mc.device.manager", "get_device_info", a);
 }

 cJSON *wl = cJSON_CreateObject();
 cJSON_AddNumberToObject(wl, "start_id", 1);
 cJSON_AddNumberToObject(wl, "end_id", 64);
 ubus_batch_push(batch, "zwrt_router.api", "router_wireless_access_list", wl);

 char *in = cJSON_PrintUnformatted(req);
 char *out = malloc(262144);
 if (in && out) {
  char *av[] = {"panel-ubus", NULL};
  int ok = run_cmd(ubus_bin, av, in, out, 262144);
  if (ok) {
   cJSON *resp = cJSON_Parse(out), *results = jget(resp, "results");
   int total = cJSON_GetArraySize(batch);
   if (cJSON_IsArray(results) && cJSON_GetArraySize(results) == total) {
    for (int i = 0; i < total; i++) {
     cJSON *spec = cJSON_GetArrayItem(batch, i);
     cJSON *entry = cJSON_GetArrayItem(results, i);
     char key[256];
     ubus_memo_key(jstr(spec, "object"), jstr(spec, "method"), jget(spec, "args"), key, sizeof(key));
     int item_ok = cJSON_IsTrue(jget(entry, "ok")) && cJSON_IsObject(jget(entry, "data"));
     ubus_memo_put(key, item_ok, jget(entry, "data"));
    }
   }
   cJSON_Delete(resp);
  }
 }
 if (in) { panel_sha256_wipe(in, strlen(in)); free(in); }
 if (out) { panel_sha256_wipe(out, 262144); free(out); }
 cJSON_Delete(req);
}

static int fast_read_trim(const char *path, char *out, size_t cap) {
 if (!cap) return 0;
 out[0] = 0;
 int fd = open(path, O_RDONLY | O_CLOEXEC);
 if (fd < 0) return 0;
 ssize_t n = read(fd, out, cap - 1);
 close(fd);
 if (n < 0) return 0;
 out[n] = 0;
 char *nl = strpbrk(out, "\r\n");
 if (nl) *nl = 0;
 return 1;
}

static int fast_dir_exists(const char *path) {
 struct stat st;
 return stat(path, &st) == 0 && S_ISDIR(st.st_mode);
}

/* Direct AF_UNIX HTTP/1.0 client for tailscaled localapi (zero curl forks). */
static cJSON *ts_api_unix_fd(int fd, const char *endpoint, const cJSON *patch) {
 struct timeval tv = {.tv_sec = 6, .tv_usec = 0};
 setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
 setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));
 char *body = patch ? cJSON_PrintUnformatted(patch) : NULL;
 char *req = NULL, *wire = NULL;
 cJSON *parsed = NULL;
 size_t body_len = body ? strlen(body) : 0;
 int req_len = patch
  ? asprintf(&req, "PATCH /localapi/v0/%s HTTP/1.0\r\nHost: local-tailscaled.sock\r\nContent-Type: application/json\r\nContent-Length: %zu\r\nConnection: close\r\n\r\n%s", endpoint, body_len, body ? body : "")
  : asprintf(&req, "GET /localapi/v0/%s HTTP/1.0\r\nHost: local-tailscaled.sock\r\nConnection: close\r\n\r\n", endpoint);
 if (req_len < 0 || !req) goto out;
 size_t sent = 0;
 while (sent < (size_t)req_len) {
  ssize_t n = send(fd, req + sent, (size_t)req_len - sent, 0);
  if (n < 0 && errno == EINTR) continue;
  if (n <= 0) goto out;
  sent += (size_t)n;
 }
 wire = malloc(524289);
 if (!wire) goto out;
 size_t used = 0;
 while (used < 524288) {
  ssize_t n = read(fd, wire + used, 524288 - used);
  if (n < 0 && errno == EINTR) continue;
  if (n < 0) goto out;
  if (n == 0) break;
  used += (size_t)n;
 }
 if (used == 524288) goto out;
 wire[used] = 0;
 int status = 0;
 char *sep = strstr(wire, "\r\n\r\n");
 if (!sep || sscanf(wire, "HTTP/%*s %d", &status) != 1 || status < 200 || status >= 300) goto out;
 *sep = 0;
 char *data = sep + 4;
 size_t count = used - (size_t)(data - wire);
 if (strcasestr(wire, "Transfer-Encoding: chunked")) {
  char *r = data, *w = data, *end = data + count;
  int complete = 0;
  while (r < end) {
   char *tail;
   unsigned long n = strtoul(r, &tail, 16);
   if (tail == r) goto out;
   char *nl = strstr(tail, "\r\n");
   if (!nl) goto out;
   r = nl + 2;
   if (!n) { complete = 1; break; }
   if (n > (unsigned long)(end - r) || end - r - (long)n < 2) goto out;
   memmove(w, r, n);
   w += n;
   r += n;
   if (r[0] != '\r' || r[1] != '\n') goto out;
   r += 2;
  }
  if (!complete) goto out;
  count = (size_t)(w - data);
  data[count] = 0;
 }
 parsed = cJSON_Parse(data);
out:
 if (body) { panel_sha256_wipe(body, body_len); free(body); }
 if (req) { panel_sha256_wipe(req, strlen(req)); free(req); }
 if (wire) { panel_sha256_wipe(wire, 524289); free(wire); }
 close(fd);
 return parsed;
}

static cJSON *ts_api_unix(const char *endpoint, const cJSON *patch) {
 char sb[256];
 const char *sock_path = FAST_PATH(sb, "/tmp/tailscale/tailscaled.sock");
 struct sockaddr_un addr;
 if (strlen(sock_path) >= sizeof(addr.sun_path)) return NULL;
 int fd = socket(AF_UNIX, SOCK_STREAM, 0);
 if (fd < 0) return NULL;
 fcntl(fd, F_SETFD, FD_CLOEXEC);
 memset(&addr, 0, sizeof(addr));
 addr.sun_family = AF_UNIX;
 snprintf(addr.sun_path, sizeof(addr.sun_path), "%s", sock_path);
 if (connect(fd, (struct sockaddr *)&addr, sizeof(addr)) < 0) {
  close(fd);
  return NULL;
 }
 return ts_api_unix_fd(fd, endpoint, patch);
}

static cJSON *profile_status_fast(int tun) {
 char pb[256], buf[64];
 const char *p = "direct";
 if (fast_read_trim(FAST_PATH(pb, "/data/u60-panel/network-profile"), buf, sizeof(buf))) {
  if (!strcmp(buf, "clash") || !strcmp(buf, "direct") || !strcmp(buf, "tailscale") || !strcmp(buf, "error"))
   p = buf;
 }
 cJSON *r = cJSON_CreateObject();
 cJSON_AddBoolToObject(r, "ok", 1);
 cJSON_AddStringToObject(r, "profile", p);
 cJSON_AddStringToObject(r, "clash_scope", "ipv4_tcp_and_dns_limited");
 cJSON_AddBoolToObject(r, "udp_proxy", 0);
 cJSON_AddBoolToObject(r, "ipv6_proxy", 0);
 cJSON_AddBoolToObject(r, "tailscale_tun", tun);
 return r;
}

static cJSON *ts_lan_status_fast(int tun) {
 char pb[256], buf[32];
 int enabled = fast_read_trim(FAST_PATH(pb, "/data/u60-panel/tailscale-lan"), buf, sizeof(buf)) && !strcmp(buf, "1");
 if (enabled && tun) return NULL; /* Needs iptables verification via tailscale-lan.sh */
 cJSON *r = reply(1, "LAN Tailnet gateway status");
 cJSON_AddBoolToObject(r, "enabled", enabled);
 cJSON_AddBoolToObject(r, "active", 0);
 cJSON_AddStringToObject(r, "scope", "tailnet_ipv4");
 return r;
}

static int cmdline_has_arg(const char *cmd, size_t n, const char *want) {
 size_t wl = strlen(want), i = 0;
 while (i < n) {
  size_t len = strnlen(cmd + i, n - i);
  if (len == wl && !memcmp(cmd + i, want, wl)) return 1;
  i += len + 1;
 }
 return 0;
}

static int ts_proc_owned(const char *proc_root, const char *pid_str, const char *bin, const char *state_arg, const char *sock_arg, char *mode_out) {
 if (!*pid_str || !strcmp(pid_str, "0") || !strcmp(pid_str, "1")) return 0;
 for (const char *p = pid_str; *p; p++) if (*p < '0' || *p > '9') return 0;
 char path[320], comm[64], link[320], cmd[2048];
 snprintf(path, sizeof(path), "%s/%s/comm", proc_root, pid_str);
 if (fast_read_trim(path, comm, sizeof(comm)) && strcmp(comm, "tailscaled") != 0) return 0;
 snprintf(path, sizeof(path), "%s/%s/exe", proc_root, pid_str);
 ssize_t ln = readlink(path, link, sizeof(link) - 1);
 if (ln <= 0) return 0;
 link[ln] = 0;
 char resolved[PATH_MAX];
 const char *real_bin = realpath(bin, resolved);
 if (strcmp(link, bin) != 0 && (!real_bin || strcmp(link, real_bin) != 0)) return 0;
 snprintf(path, sizeof(path), "%s/%s/cmdline", proc_root, pid_str);
 int fd = open(path, O_RDONLY | O_CLOEXEC);
 if (fd < 0) return 0;
 ssize_t cn = read(fd, cmd, sizeof(cmd) - 1);
 close(fd);
 if (cn <= 0) return 0;
 cmd[cn] = 0;
 if (!cmdline_has_arg(cmd, (size_t)cn, state_arg) || !cmdline_has_arg(cmd, (size_t)cn, sock_arg)) return 0;
 if (mode_out) {
  if (cmdline_has_arg(cmd, (size_t)cn, "--tun=tailscale0")) strcpy(mode_out, "tun");
  else if (cmdline_has_arg(cmd, (size_t)cn, "--tun=userspace-networking")) strcpy(mode_out, "userspace");
  else strcpy(mode_out, "unknown");
 }
 return 1;
}

static cJSON *ts_mode_status_fast(const char *known_backend, int tun) {
 char pb1[256], pb2[256], pb3[256], pb4[256], pb5[256], mode_buf[32], pid_buf[32];
 const char *proc_root = FAST_PATH(pb1, "/proc");
 if (!fast_dir_exists(proc_root)) return NULL;
 const char *saved = (fast_read_trim(FAST_PATH(pb2, "/data/u60-panel/tailscale-mode"), mode_buf, sizeof(mode_buf)) && !strcmp(mode_buf, "tun")) ? "tun" : "userspace";
 const char *bin = FAST_PATH(pb3, "/data/tailscale/bin/tailscaled");
 char state_arg[300], sock_arg[300];
 snprintf(state_arg, sizeof(state_arg), "--state=%s", FAST_PATH(pb4, "/data/tailscale/tailscaled.state"));
 snprintf(sock_arg, sizeof(sock_arg), "--socket=%s", FAST_PATH(pb5, "/tmp/tailscale/tailscaled.sock"));

 char owner[32] = "", active[24] = "unknown";
 int multiple = 0;
 char pid_file[256];
 if (fast_read_trim(FAST_PATH(pid_file, "/data/tailscale/tailscaled.pid"), pid_buf, sizeof(pid_buf))) {
  if (ts_proc_owned(proc_root, pid_buf, bin, state_arg, sock_arg, active))
   snprintf(owner, sizeof(owner), "%s", pid_buf);
 }
 DIR *dir = opendir(proc_root);
 if (!dir) return NULL;
 struct dirent *de;
 while ((de = readdir(dir)) != NULL) {
  if (de->d_name[0] < '1' || de->d_name[0] > '9') continue;
  if (*owner && !strcmp(de->d_name, owner)) continue;
  char cand_mode[24] = "unknown";
  if (ts_proc_owned(proc_root, de->d_name, bin, state_arg, sock_arg, cand_mode)) {
   if (*owner) { multiple = 1; break; }
   snprintf(owner, sizeof(owner), "%s", de->d_name);
   snprintf(active, sizeof(active), "%s", cand_mode);
  }
 }
 closedir(dir);
 if (multiple) return NULL;

 const char *backend = "Unknown";
 if (*owner && known_backend &&
     (!strcmp(known_backend, "Running") || !strcmp(known_backend, "Stopped") ||
      !strcmp(known_backend, "Starting") || !strcmp(known_backend, "NeedsLogin") ||
      !strcmp(known_backend, "NeedsMachineAuth") || !strcmp(known_backend, "NoState")))
  backend = known_backend;
 const char *mode = strcmp(active, "unknown") ? active : saved;
 cJSON *r = reply(1, "Mode status read; interface presence alone is not forwarding validation");
 cJSON_AddStringToObject(r, "mode", mode);
 cJSON_AddStringToObject(r, "configured_mode", saved);
 cJSON_AddStringToObject(r, "backend", backend);
 cJSON_AddBoolToObject(r, "running", !strcmp(backend, "Running"));
 cJSON_AddBoolToObject(r, "tun_ready", tun);
 cJSON_AddBoolToObject(r, "rolled_back", 0);
 return r;
}

static int wifi_password_verified_fast(char *stamp_out, size_t stamp_cap) {
 char pb[256], b1[256], b2[256];
 const char *marker_path = FAST_PATH(pb, "/data/u60-panel/wifi-password-verified");
 struct stat st;
 if (lstat(marker_path, &st) || !S_ISREG(st.st_mode) || (st.st_mode & 0022)) return 0;
#ifndef FAST_TEST_ROOT_VAR
 if (st.st_uid != 0) return 0;
#endif
 FILE *f = fopen(marker_path, "r");
 if (!f) return 0;
 char marker[512];
 size_t n = fread(marker, 1, sizeof(marker) - 1, f);
 marker[n] = 0;
 fclose(f);
 cJSON *m = cJSON_Parse(marker);
 const char *paths[] = {FAST_PATH(b1, "/usr/bin/zte_topsw_wlan"), FAST_PATH(b2, "/usr/lib/libztecrypto.so")};
 const char *keys[] = {"wlan_sha256", "crypto_sha256"};
 char digests[2][65] = {{0}, {0}};
 int ok = m != NULL;
 for (int i = 0; i < 2 && ok; i++) {
  const char *want = jstr(m, keys[i]);
  if (strlen(want) != 64) { ok = 0; break; }
  ok = panel_sha256_file(paths[i], digests[i]) && !strcmp(digests[i], want);
 }
 if (ok && stamp_out && stamp_cap) snprintf(stamp_out, stamp_cap, "%s:%s", digests[0], digests[1]);
 cJSON_Delete(m);
 return ok;
}

static int uci_sleep_fast(char *out, size_t cap) {
 char pb1[256], pb2[256];
 if (!state_cache_active || access(FAST_PATH(pb1, "/tmp/.uci/zwrt_sleep"), F_OK) == 0) return 0;
 FILE *f = fopen(FAST_PATH(pb2, "/etc/config/zwrt_sleep"), "r");
 if (!f) return 0;
 char line[256];
 int in_sec = 0, found = 0;
 while (fgets(line, sizeof(line), f)) {
  char *p = line;
  while (*p == ' ' || *p == '\t') p++;
  if (!strncmp(p, "config ", 7)) {
   in_sec = 0;
   p += 7;
   while (*p && *p != ' ' && *p != '\t' && *p != '\r' && *p != '\n') p++;
   while (*p == ' ' || *p == '\t') p++;
   char q = (*p == '\'' || *p == '"') ? *p++ : 0;
   char name[64]; size_t k = 0;
   while (*p && ((q && *p != q) || (!q && *p != ' ' && *p != '\t' && *p != '\r' && *p != '\n')) && k + 1 < sizeof(name))
    name[k++] = *p++;
   name[k] = 0;
   in_sec = !strcmp(name, "ztmp_time");
  } else if (in_sec && !strncmp(p, "option ", 7)) {
   p += 7;
   while (*p == ' ' || *p == '\t') p++;
   if (!strncmp(p, "SysIdTime", 9) && (p[9] == ' ' || p[9] == '\t')) {
    p += 9;
    while (*p == ' ' || *p == '\t') p++;
    char q = (*p == '\'' || *p == '"') ? *p++ : 0;
    size_t k = 0;
    while (*p && ((q && *p != q) || (!q && *p != ' ' && *p != '\t' && *p != '\r' && *p != '\n')) && k + 1 < cap)
     out[k++] = *p++;
    out[k] = 0;
    found = k > 0;
   }
  }
 }
 fclose(f);
 return found;
}

static int valid_alnum_token(const char *s, const char *extra) {
 if (!s || !*s) return 0;
 for (const unsigned char *p = (const unsigned char *)s; *p; p++) {
  if ((*p >= 'a' && *p <= 'z') || (*p >= 'A' && *p <= 'Z') || (*p >= '0' && *p <= '9')) continue;
  if (extra && strchr(extra, *p)) continue;
  return 0;
 }
 return 1;
}

static void check_carrier_bridge(const char *net_root, const char *ifname, int *carrier, int *bridged) {
 char p[384], v[32], link[384];
 snprintf(p, sizeof(p), "%s/%s/carrier", net_root, ifname);
 if (!fast_read_trim(p, v, sizeof(v)) || strcmp(v, "1") != 0) return;
 *carrier = 1;
 snprintf(p, sizeof(p), "%s/%s/master", net_root, ifname);
 ssize_t n = readlink(p, link, sizeof(link) - 1);
 if (n > 0) {
  link[n] = 0;
  const char *base = strrchr(link, '/');
  if (base && !strcmp(base + 1, "br-lan")) *bridged = 1;
 }
}

static cJSON *usb_macnet_status_fast(void) {
 char gbuf[256], nbuf[256], ubuf[256], cfg_root[320];
 const char *gadget = FAST_PATH(gbuf, "/sys/kernel/config/usb_gadget/g1");
 const char *net_root = FAST_PATH(nbuf, "/sys/class/net");
 const char *udcs = FAST_PATH(ubuf, "/sys/class/udc");
 int adb = 0, rndis = 0, ecm = 0, ncm = 0, carrier = 0, bridged = 0;

 snprintf(cfg_root, sizeof(cfg_root), "%s/configs", gadget);
 DIR *cd = opendir(cfg_root);
 if (cd) {
  struct dirent *ce;
  while ((ce = readdir(cd)) != NULL) {
   if (strncmp(ce->d_name, "c.", 2) != 0) continue;
   char cpath[384];
   snprintf(cpath, sizeof(cpath), "%s/%s", cfg_root, ce->d_name);
   DIR *fd = opendir(cpath);
   if (!fd) continue;
   struct dirent *fe;
   while ((fe = readdir(fd)) != NULL) {
    if (fe->d_name[0] != 'f') continue;
    char lpath[448], target[384];
    snprintf(lpath, sizeof(lpath), "%s/%s", cpath, fe->d_name);
    ssize_t ln = readlink(lpath, target, sizeof(target) - 1);
    if (ln <= 0) continue;
    target[ln] = 0;
    const char *fn = strrchr(target, '/');
    fn = fn ? fn + 1 : target;
    const char *def1 = NULL, *def2 = NULL;
    if (!strcmp(fn, "gsi.ecm") || !strcmp(fn, "ecm.ecm")) { ecm = 1; def1 = "ecm0"; def2 = "usb0"; }
    else if (!strcmp(fn, "ncm.0")) { ncm = 1; def1 = "usb0"; }
    else if (!strcmp(fn, "gsi.rndis") || !strcmp(fn, "rndis.rndis")) { rndis = 1; def1 = "rndis0"; }
    else if (!strcmp(fn, "ffs.adb")) { adb = 1; continue; }
    else continue;

    char ifp[384], detected[64];
    snprintf(ifp, sizeof(ifp), "%s/functions/%s/ifname", gadget, fn);
    if (fast_read_trim(ifp, detected, sizeof(detected)) &&
        strcmp(detected, "(unnamed net_device)") != 0 &&
        valid_alnum_token(detected, "_.-")) {
     check_carrier_bridge(net_root, detected, &carrier, &bridged);
    } else {
     if (def1) check_carrier_bridge(net_root, def1, &carrier, &bridged);
     if (def2) check_carrier_bridge(net_root, def2, &carrier, &bridged);
    }
   }
   closedir(fd);
  }
  closedir(cd);
 }

 const char *mode = "unknown";
 int count = 0;
 if (rndis) { mode = "rndis"; count++; }
 if (ecm) { mode = "ecm"; count++; }
 if (ncm) { mode = "ncm"; count++; }
 if (count > 1) mode = "mixed";

 int bound = 0, configured = 0;
 char udc_path[320], udc[128], ustate_path[384], ustate[64];
 snprintf(udc_path, sizeof(udc_path), "%s/UDC", gadget);
 if (fast_read_trim(udc_path, udc, sizeof(udc)) && valid_alnum_token(udc, "._-")) {
  bound = 1;
  snprintf(ustate_path, sizeof(ustate_path), "%s/%s/state", udcs, udc);
  if (fast_read_trim(ustate_path, ustate, sizeof(ustate)) && !strcmp(ustate, "configured"))
   configured = 1;
 }
 if (!configured) { carrier = 0; bridged = 0; }

 char tbuf[256], trial[32] = "idle", ecm_trial[32] = "idle";
 if (fast_read_trim(FAST_PATH(tbuf, "/tmp/u60-ncm-trial/state"), trial, sizeof(trial))) {
  if (strcmp(trial, "idle") && strcmp(trial, "pending") && strcmp(trial, "active") && strcmp(trial, "restored") && strcmp(trial, "failed"))
   strcpy(trial, "failed");
 } else strcpy(trial, "idle");
 if (fast_read_trim(FAST_PATH(tbuf, "/tmp/u60-ecm-trial/state"), ecm_trial, sizeof(ecm_trial))) {
  if (strcmp(ecm_trial, "idle") && strcmp(ecm_trial, "pending") && strcmp(ecm_trial, "active") && strcmp(ecm_trial, "restored") && strcmp(ecm_trial, "failed"))
   strcpy(ecm_trial, "failed");
 } else strcpy(ecm_trial, "idle");

 char fpath[384];
 snprintf(fpath, sizeof(fpath), "%s/functions/ncm.0", gadget);
 int ncm_present = fast_dir_exists(fpath);
 int ncm_comp = access(FAST_PATH(tbuf, "/data/u60-panel/usb-ncm-composition.sh"), X_OK) == 0;
 if (!ncm_comp) ncm_comp = access(FAST_PATH(tbuf, "/sbin/usb/compositions/908C"), X_OK) == 0;
 if (!ncm_comp) ncm_comp = access(FAST_PATH(tbuf, "/sbin/usb/compositions/908c"), X_OK) == 0;
 snprintf(fpath, sizeof(fpath), "%s/functions/gsi.ecm", gadget);
 int ecm_present = fast_dir_exists(fpath);
 if (!ecm_present) {
  snprintf(fpath, sizeof(fpath), "%s/functions/ecm.ecm", gadget);
  ecm_present = fast_dir_exists(fpath);
 }

 int ok = strcmp(mode, "unknown") != 0;
 cJSON *r = cJSON_CreateObject();
 cJSON_AddBoolToObject(r, "ok", ok);
 cJSON_AddStringToObject(r, "mode", mode);
 cJSON_AddBoolToObject(r, "rndis_function", rndis);
 cJSON_AddBoolToObject(r, "ecm_function", ecm);
 cJSON_AddBoolToObject(r, "ncm_function", ncm);
 cJSON_AddBoolToObject(r, "adb_function", adb);
 cJSON_AddBoolToObject(r, "bound", bound);
 cJSON_AddBoolToObject(r, "configured", configured);
 cJSON_AddBoolToObject(r, "carrier", carrier);
 cJSON_AddBoolToObject(r, "bridged", bridged);
 cJSON_AddBoolToObject(r, "switch_available", 0);
 cJSON_AddBoolToObject(r, "ncm_present", ncm_present);
 cJSON_AddBoolToObject(r, "ncm_composition", ncm_comp);
 cJSON_AddStringToObject(r, "trial_state", trial);
 cJSON_AddBoolToObject(r, "ecm_present", ecm_present);
 cJSON_AddStringToObject(r, "ecm_trial_state", ecm_trial);
 return r;
}

static int proc_has_comm(const char *proc_root, const char *want) {
 DIR *d = opendir(proc_root);
 if (!d) return 0;
 struct dirent *de;
 int found = 0;
 while ((de = readdir(d)) != NULL) {
  if (de->d_name[0] < '1' || de->d_name[0] > '9') continue;
  char p[320], comm[64];
  snprintf(p, sizeof(p), "%s/%s/comm", proc_root, de->d_name);
  if (fast_read_trim(p, comm, sizeof(comm)) && !strcmp(comm, want)) { found = 1; break; }
 }
 closedir(d);
 return found;
}

static int mounts_has_target(const char *mounts_path, const char *target) {
 FILE *f = fopen(mounts_path, "r");
 if (!f) return 0;
 char line[1024], needle[300];
 snprintf(needle, sizeof(needle), " %s ", target);
 int found = 0;
 while (fgets(line, sizeof(line), f)) {
  if (strstr(line, needle)) { found = 1; break; }
 }
 fclose(f);
 return found;
}

static cJSON *usb_macnet_owner_status_fast(void) {
 static const char *EXPECTED = "a02435921bf6340773967eb7764b685fef78964af7ae4260383ab5514ad9093e";
 char pb1[256], pb2[256], pb3[256], pb4[256], pb5[256], buf[64];
 int enabled = fast_read_trim(FAST_PATH(pb1, "/data/u60-panel/usb-macnet-enabled"), buf, sizeof(buf)) && !strcmp(buf, "1");
 char phase[32] = "idle";
 if (fast_read_trim(FAST_PATH(pb1, "/tmp/u60-macnet/phase"), phase, sizeof(phase))) {
  static const char *const valid_phases[] = {"queued", "switching", "enabled", "disabled", "restoring", "failed", "recovery_failed", "idle", "waiting"};
  int ok_p = 0;
  for (size_t i = 0; i < sizeof(valid_phases) / sizeof(valid_phases[0]); i++)
   if (!strcmp(phase, valid_phases[i])) { ok_p = 1; break; }
  if (!ok_p) strcpy(phase, "failed");
 } else strcpy(phase, "idle");

 const char *gadget = FAST_PATH(pb2, "/sys/kernel/config/usb_gadget/g1");
 char krel[64] = "";
#ifdef FAST_TEST_ROOT_VAR
 if (!fast_read_trim(FAST_PATH(pb3, "/proc/sys/kernel/osrelease"), krel, sizeof(krel))) krel[0] = 0;
#else
 struct utsname un;
 if (uname(&un) == 0) snprintf(krel, sizeof(krel), "%s", un.release);
#endif
 char compat[64] = "", p_ecm[320], p_adb[320];
 fast_read_trim(FAST_PATH(pb3, "/data/u60-panel/compat-mode"), compat, sizeof(compat));
 snprintf(p_ecm, sizeof(p_ecm), "%s/functions/gsi.ecm", gadget);
 snprintf(p_adb, sizeof(p_adb), "%s/functions/ffs.adb", gadget);

 int available = 0;
 if (!strcmp(krel, "5.15.194-perf") && !strcmp(compat, "b31-ui-first") && fast_dir_exists(p_ecm) && fast_dir_exists(p_adb)) {
  const char *vendor = FAST_PATH(pb3, "/sbin/usb/compositions/usb_switch");
  const char *hook = FAST_PATH(pb4, "/data/u60-panel/usb-macnet-hook.sh");
  const char *orig = FAST_PATH(pb5, "/data/u60-panel/usb-macnet-private/factory-usb-switch.sh");
  char mpath[256], dv[65], dh[65], dorig[65];
  if (mounts_has_target(FAST_PATH(mpath, "/proc/mounts"), "/sbin/usb/compositions/usb_switch")) {
   available = panel_sha256_file(vendor, dv) && panel_sha256_file(hook, dh) && !strcmp(dv, dh) &&
               panel_sha256_file(orig, dorig) && !strcmp(dorig, EXPECTED);
  } else {
   available = panel_sha256_file(vendor, dv) && !strcmp(dv, EXPECTED);
  }
 }

 int active = 0;
 char f1[384], target[384];
 snprintf(f1, sizeof(f1), "%s/configs/c.1/f1", gadget);
 ssize_t ln = readlink(f1, target, sizeof(target) - 1);
 if (ln > 0) {
  target[ln] = 0;
  const char *base = strrchr(target, '/');
  if (base && !strcmp(base + 1, "gsi.ecm")) {
   char c1[384];
   snprintf(c1, sizeof(c1), "%s/configs/c.1", gadget);
   int adb_found = 0;
   DIR *d = opendir(c1);
   if (d) {
    struct dirent *de;
    while ((de = readdir(d)) != NULL) {
     if (de->d_name[0] != 'f') continue;
     char fp[448], ft[384];
     snprintf(fp, sizeof(fp), "%s/%s", c1, de->d_name);
     ssize_t fn = readlink(fp, ft, sizeof(ft) - 1);
     if (fn > 0) {
      ft[fn] = 0;
      const char *fb = strrchr(ft, '/');
      if (fb && !strcmp(fb + 1, "ffs.adb")) { adb_found = 1; break; }
     }
    }
    closedir(d);
   }
   char udc_p[320], id_p[320], udc[64], idp[32];
   snprintf(udc_p, sizeof(udc_p), "%s/UDC", gadget);
   snprintf(id_p, sizeof(id_p), "%s/idProduct", gadget);
   struct stat bst;
   int bind_busy = stat(FAST_PATH(pb3, "/tmp/usb_bind_in_progress"), &bst) == 0 && bst.st_size > 0;
   if (adb_found && !bind_busy &&
       fast_read_trim(udc_p, udc, sizeof(udc)) && *udc &&
       fast_read_trim(id_p, idp, sizeof(idp)) && !strcmp(idp, "0x1404") &&
       fast_dir_exists(FAST_PATH(pb4, "/sys/class/net/ecm0/brport")) &&
       proc_has_comm(FAST_PATH(pb5, "/proc"), "adbd")) {
    active = 1;
   }
  }
 }

 cJSON *r = cJSON_CreateObject();
 cJSON_AddBoolToObject(r, "ok", 1);
 cJSON_AddBoolToObject(r, "enabled", enabled);
 cJSON_AddBoolToObject(r, "active", active);
 cJSON_AddBoolToObject(r, "available", available);
 cJSON_AddStringToObject(r, "phase", phase);
 return r;
}

static void save_cpu_stamp(const char *stamp_path, long long at_ms, const unsigned long long v[8]) {
 char tmp[300], line[256];
 snprintf(tmp, sizeof(tmp), "%s.tmp.%ld", stamp_path, (long)getpid());
 int fd = open(tmp, O_WRONLY | O_CREAT | O_TRUNC | O_NOFOLLOW | O_CLOEXEC, 0600);
 if (fd < 0) return;
 int n = snprintf(line, sizeof(line), "%lld %llu %llu %llu %llu %llu %llu %llu %llu\n",
  at_ms, v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7]);
 if (n > 0 && write(fd, line, (size_t)n) == n) {
  close(fd);
  if (rename(tmp, stamp_path) != 0) unlink(tmp);
 } else {
  close(fd);
  unlink(tmp);
 }
}

static int cpu_sample_fast(double *out_pct) {
 char pb1[256], pb2[256];
 const char *stat_path = FAST_PATH(pb1, "/proc/stat");
 const char *stamp_path = FAST_PATH(pb2, "/tmp/u60-cpu-stat");
 unsigned long long v1[8] = {0}, v2[8] = {0};
 FILE *f = fopen(stat_path, "r");
 if (!f) return 0;
 int got2 = fscanf(f, "cpu %llu %llu %llu %llu %llu %llu %llu %llu",
  &v2[0], &v2[1], &v2[2], &v2[3], &v2[4], &v2[5], &v2[6], &v2[7]);
 fclose(f);
 if (got2 != 8) return 0;

 long long now = ms(), prev_ms = 0;
 int got1 = 0;
 int sfd = open(stamp_path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC);
 if (sfd >= 0) {
  struct stat st;
  if (fstat(sfd, &st) == 0 && S_ISREG(st.st_mode) && st.st_uid == geteuid() && !(st.st_mode & 0077)) {
   char buf[256];
   ssize_t n = read(sfd, buf, sizeof(buf) - 1);
   if (n > 0) {
    buf[n] = 0;
    got1 = sscanf(buf, "%lld %llu %llu %llu %llu %llu %llu %llu %llu",
     &prev_ms, &v1[0], &v1[1], &v1[2], &v1[3], &v1[4], &v1[5], &v1[6], &v1[7]);
   }
  }
  close(sfd);
 }

 if (got1 == 9 && now > prev_ms && now - prev_ms <= 60000) {
  unsigned long long a = 0, z = 0;
  for (int k = 0; k < 8; k++) { a += v1[k]; z += v2[k]; }
  if (z > a && v2[3] >= v1[3] && v2[4] >= v1[4] && (z - a) >= (v2[3] - v1[3]) + (v2[4] - v1[4])) {
   save_cpu_stamp(stamp_path, now, v2);
   *out_pct = 100.0 * (double)((z - a) - (v2[3] - v1[3]) - (v2[4] - v1[4])) / (double)(z - a);
   return 1;
  }
 }

 /* First sample or stale/rebooted stamp: take a brief 20ms baseline once. */
 memcpy(v1, v2, sizeof(v1));
 struct timespec delay = {0, 20000000};
 nanosleep(&delay, NULL);
 f = fopen(stat_path, "r");
 if (!f) return 0;
 got2 = fscanf(f, "cpu %llu %llu %llu %llu %llu %llu %llu %llu",
  &v2[0], &v2[1], &v2[2], &v2[3], &v2[4], &v2[5], &v2[6], &v2[7]);
 fclose(f);
 if (got2 != 8) return 0;
 save_cpu_stamp(stamp_path, ms(), v2);
 unsigned long long a = 0, z = 0;
 for (int k = 0; k < 8; k++) { a += v1[k]; z += v2[k]; }
 if (z <= a || v2[3] < v1[3] || v2[4] < v1[4] || (z - a) < (v2[3] - v1[3]) + (v2[4] - v1[4])) return 0;
 *out_pct = 100.0 * (double)((z - a) - (v2[3] - v1[3]) - (v2[4] - v1[4])) / (double)(z - a);
 return 1;
}
#endif
