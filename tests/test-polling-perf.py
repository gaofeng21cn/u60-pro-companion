#!/usr/bin/env python3
"""Unit and subprocess-budget verification for 10s polling optimizations."""

import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PANEL_DIR = ROOT / "panel"
VENDOR_DIR = PANEL_DIR / "vendor"

C_HARNESS = r"""
#define _GNU_SOURCE
#define FAST_TEST_ROOT_VAR 1
#include <assert.h>
#include <math.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>
#include "cJSON.h"

static cJSON *fixture = NULL;
static int fork_counter = 0;

static long long ms(void) {
 struct timespec ts;
 clock_gettime(CLOCK_MONOTONIC, &ts);
 return (long long)ts.tv_sec * 1000LL + ts.tv_nsec / 1000000LL;
}

static cJSON *jget(const cJSON *o, const char *k) {
 return cJSON_GetObjectItemCaseSensitive((cJSON *)o, k);
}

static const char *jstr(const cJSON *o, const char *k) {
 cJSON *v = jget(o, k);
 return (cJSON_IsString(v) && v->valuestring) ? v->valuestring : "";
}

static cJSON *reply(int ok, const char *msg) {
 cJSON *r = cJSON_CreateObject();
 cJSON_AddBoolToObject(r, "ok", ok);
 cJSON_AddStringToObject(r, "message", msg ? msg : "");
 return r;
}

static int run_cmd(const char *file, char *const argv[], const char *input, char *out, size_t cap) {
 int in_p[2], out_p[2];
 if (cap) out[0] = 0;
 if (pipe(in_p) || pipe(out_p)) return 0;
 fork_counter++;
 pid_t pid = fork();
 if (pid < 0) return 0;
 if (pid == 0) {
  dup2(in_p[0], 0);
  dup2(out_p[1], 1);
  close(in_p[0]); close(in_p[1]); close(out_p[0]); close(out_p[1]);
  execv(file, argv);
  _exit(127);
 }
 close(in_p[0]);
 close(out_p[1]);
 if (input && *input) {
  size_t len = strlen(input), off = 0;
  while (off < len) {
   ssize_t w = write(in_p[1], input + off, len - off);
   if (w <= 0) break;
   off += (size_t)w;
  }
 }
 close(in_p[1]);
 size_t used = 0;
 while (cap && used + 1 < cap) {
  ssize_t n = read(out_p[0], out + used, cap - 1 - used);
  if (n <= 0) break;
  used += (size_t)n;
 }
 if (cap) out[used] = 0;
 close(out_p[0]);
 int st = 0;
 waitpid(pid, &st, 0);
 return WIFEXITED(st) && WEXITSTATUS(st) == 0;
}

#include "panel-control-fast.h"

struct mock_http_arg {
 int fd;
 int chunked_get;
};

static void *mock_tailscaled_peer(void *arg) {
 struct mock_http_arg *m = (struct mock_http_arg *)arg;
 char req[4096];
 size_t used = 0;
 while (used + 1 < sizeof(req)) {
  ssize_t n = recv(m->fd, req + used, sizeof(req) - 1 - used, 0);
  if (n <= 0) break;
  used += (size_t)n;
  req[used] = 0;
  if (strstr(req, "\r\n\r\n")) {
   if (!m->chunked_get) {
    char *sep = strstr(req, "\r\n\r\n");
    int clen = 0;
    char *cl = strcasestr(req, "Content-Length:");
    if (cl) sscanf(cl + 15, "%d", &clen);
    if ((int)(used - (size_t)((sep + 4) - req)) < clen) continue;
   }
   break;
  }
 }
 if (m->chunked_get) {
  assert(strncmp(req, "GET /localapi/v0/status?peers=true HTTP/1.0\r\n", 45) == 0);
  const char *resp =
   "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\n\r\n"
   "13\r\n{\"BackendState\":\"Ru\r\n"
   "1b\r\nnning\",\"TailscaleIPs\":[\"1\"]\r\n"
   "1\r\n}\r\n"
   "0\r\n\r\n";
  (void)!send(m->fd, resp, strlen(resp), 0);
 } else {
  assert(strncmp(req, "PATCH /localapi/v0/prefs HTTP/1.0\r\n", 35) == 0);
  assert(strstr(req, "\"AdvertiseRoutes\":[\"192.168.0.0/24\"]") != NULL);
  const char *resp =
   "HTTP/1.0 200 OK\r\nContent-Type: application/json\r\n\r\n"
   "{\"patched\":true}";
  (void)!send(m->fd, resp, strlen(resp), 0);
 }
 close(m->fd);
 return NULL;
}

int main(int argc, char **argv) {
 assert(argc == 3);
 fast_test_root = argv[1];
 const char *expected_big_sha = argv[2];

 /* 1. FIPS 180-4 SHA-256 vectors */
 char hex[65];
 panel_sha256_mem("", 0, hex);
 assert(!strcmp(hex, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"));
 panel_sha256_mem("abc", 3, hex);
 assert(!strcmp(hex, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"));
 panel_sha256_mem("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq", 56, hex);
 assert(!strcmp(hex, "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1"));

 char big_path[256], dir_path[256];
 snprintf(big_path, sizeof(big_path), "%s/big.bin", fast_test_root);
 snprintf(dir_path, sizeof(dir_path), "%s/tmp", fast_test_root);
 assert(panel_sha256_file(big_path, hex) == 1);
 assert(!strcmp(hex, expected_big_sha));
 assert(panel_sha256_file(dir_path, hex) == 0);

 /* 2. Batch ubus prefetch + memoization + mutation bypass */
 fork_counter = 0;
 state_cache_active = 1;
 ubus_prefetch_state();
 assert(fork_counter == 1);
 assert(ubus_memo_n == 35);

 cJSON *bat = NULL;
 char key[256];
 ubus_memo_key("zwrt_bsp.battery", "list", NULL, key, sizeof(key));
 assert(ubus_memo_find(key, &bat) == 1 && bat != NULL);
 assert(cJSON_GetObjectItem(bat, "battery_capacity")->valueint == 88);
 cJSON_Delete(bat);
 assert(fork_counter == 1);

 assert(ubus_is_readonly_call("zwrt_bsp.battery", "list") == 1);
 assert(ubus_is_readonly_call("zwrt_router.api", "router_get_dns_para") == 1);
 assert(ubus_is_readonly_call("zwrt_router.api", "router_set_firewall_switch") == 0);
 assert(ubus_is_readonly_call("zwrt_wlan", "wlan_uci_set") == 0);
 assert(ubus_is_readonly_call("zte_nwinfo_api", "nwinfo_set_netselect") == 0);

 /* 3. Direct AF_UNIX HTTP/1.0 Tailscale localapi (chunked GET + JSON PATCH) */
 int prev_forks = fork_counter;
 int sv[2];
 pthread_t th;
 assert(socketpair(AF_UNIX, SOCK_STREAM, 0, sv) == 0);
 struct mock_http_arg mget = {.fd = sv[1], .chunked_get = 1};
 assert(pthread_create(&th, NULL, mock_tailscaled_peer, &mget) == 0);
 cJSON *st = ts_api_unix_fd(sv[0], "status?peers=true", NULL);
 pthread_join(th, NULL);
 assert(st != NULL);
 assert(!strcmp(jstr(st, "BackendState"), "Running"));
 cJSON_Delete(st);

 assert(socketpair(AF_UNIX, SOCK_STREAM, 0, sv) == 0);
 struct mock_http_arg mpatch = {.fd = sv[1], .chunked_get = 0};
 assert(pthread_create(&th, NULL, mock_tailscaled_peer, &mpatch) == 0);
 cJSON *patch = cJSON_Parse("{\"AdvertiseRoutes\":[\"192.168.0.0/24\"]}");
 cJSON *pr = ts_api_unix_fd(sv[0], "prefs", patch);
 pthread_join(th, NULL);
 cJSON_Delete(patch);
 assert(pr != NULL && cJSON_IsTrue(jget(pr, "patched")));
 cJSON_Delete(pr);
 assert(fork_counter == prev_forks);

 /* 4. Zero-fork status fast paths */
 char stamp[160] = "";
 assert(wifi_password_verified_fast(stamp, sizeof(stamp)) == 1);
 assert(strlen(stamp) == 129);

 char sleep_val[32] = "";
 assert(uci_sleep_fast(sleep_val, sizeof(sleep_val)) == 1);
 assert(!strcmp(sleep_val, "15"));
 /* Uncommitted /tmp/.uci/zwrt_sleep delta must bypass fast reader */
 char delta_path[256];
 snprintf(delta_path, sizeof(delta_path), "%s/tmp/.uci/zwrt_sleep", fast_test_root);
 FILE *df = fopen(delta_path, "w"); assert(df); fputs("zwrt_sleep.ztmp_time.SysIdTime='30'\n", df); fclose(df);
 assert(uci_sleep_fast(sleep_val, sizeof(sleep_val)) == 0);

 cJSON *prof = profile_status_fast(1);
 assert(!strcmp(jstr(prof, "profile"), "clash") && cJSON_IsTrue(jget(prof, "tailscale_tun")));
 cJSON_Delete(prof);

 cJSON *lan_off = ts_lan_status_fast(1);
 assert(lan_off != NULL && !cJSON_IsTrue(jget(lan_off, "enabled")));
 cJSON_Delete(lan_off);

 cJSON *usb = usb_macnet_status_fast();
 assert(cJSON_IsTrue(jget(usb, "ok")) && !strcmp(jstr(usb, "mode"), "ecm"));
 assert(cJSON_IsTrue(jget(usb, "ecm_function")) && cJSON_IsTrue(jget(usb, "adb_function")));
 assert(cJSON_IsTrue(jget(usb, "configured")) && cJSON_IsTrue(jget(usb, "carrier")) && cJSON_IsTrue(jget(usb, "bridged")));
 cJSON_Delete(usb);

 cJSON *owner = usb_macnet_owner_status_fast();
 assert(cJSON_IsTrue(jget(owner, "ok")) && cJSON_IsTrue(jget(owner, "enabled")));
 assert(cJSON_IsTrue(jget(owner, "active")) && !cJSON_IsTrue(jget(owner, "available")));
 cJSON_Delete(owner);

 cJSON *tsm = ts_mode_status_fast("Running", 1);
 assert(tsm != NULL && !strcmp(jstr(tsm, "mode"), "tun") && cJSON_IsTrue(jget(tsm, "running")));
 cJSON_Delete(tsm);

 /* Verify ts_api_unix fails closed cleanly when socket file is absent */
 assert(ts_api_unix("status", NULL) == NULL);

 /* Also verify negative ubus batch entry (e.g. failed method) stays cached as ok=0 / NULL */
 cJSON *fail_val = (cJSON *)0x1;
 char fail_key[256];
 ubus_memo_key("zwrt_redirect.api", "get_second_auth_fail_list", NULL, fail_key, sizeof(fail_key));
 assert(ubus_memo_find(fail_key, &fail_val) == 1 && fail_val == NULL);

 /* 5. Zero-sleep CPU delta sampling on warm stamp */
 double cpu1 = -1.0, cpu2 = -1.0;
 /* Static mock file does not tick during 20ms cold baseline -> returns 0 (no div-by-zero) while writing stamp */
 assert(cpu_sample_fast(&cpu1) == 0);
 /* Advance mock /proc/stat counters: +20 user, +5 sys, +75 idle => 25.0% */
 char stat_file[256];
 snprintf(stat_file, sizeof(stat_file), "%s/proc/stat", fast_test_root);
 usleep(2000);
 FILE *sf = fopen(stat_file, "w"); assert(sf);
 fprintf(sf, "cpu  120 0 35 875 0 0 0 0 0 0\n");
 fclose(sf);
 long long t0 = ms();
 assert(cpu_sample_fast(&cpu2) == 1);
 long long elapsed = ms() - t0;
 assert(elapsed < 15);
 assert(fabs(cpu2 - 25.0) < 0.01);
 assert(fork_counter == 1);

 ubus_memo_clear();
 puts("PASS: pure-C SHA-256, 1-fork 35-call ubus batch, 0-fork AF_UNIX Tailscale HTTP/chunked, 0-fork USB/Wi-Fi/UCI/Tailscale status, and <15ms zero-sleep CPU delta");
 return 0;
}
"""


UBUS_STUB_C = r"""
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <stdbool.h>
#include <libubus.h>
#include <libubox/blobmsg_json.h>

void *dlopen(const char *p, int mode) { (void)p; (void)mode; return (void *)1; }

static struct ubus_context dummy_ctx;
struct ubus_context *ubus_connect(const char *path) { (void)path; return &dummy_ctx; }
void ubus_free(struct ubus_context *ctx) { (void)ctx; }
int ubus_lookup_id(struct ubus_context *ctx, const char *path, uint32_t *id) {
 (void)ctx;
 *id = !strcmp(path, "zwrt_bsp.battery") ? 100u : 200u;
 return 0;
}
int blob_buf_init(struct blob_buf *buf, int id) { (void)id; memset(buf, 0, sizeof(*buf)); return 0; }
void blob_buf_free(struct blob_buf *buf) { (void)buf; }
bool blobmsg_add_json_from_string(struct blob_buf *b, const char *str) { (void)b; return str != NULL; }
char *blobmsg_format_json_with_cb(struct blob_attr *attr, bool list, blobmsg_json_format_t cb, void *priv, int indent) {
 (void)list; (void)cb; (void)priv; (void)indent;
 if ((uintptr_t)attr == 1u) return strdup("{\"battery_capacity\":88,\"battery_temperature\":340}");
 return strdup("{\"mock\":\"ok\"}");
}
int ubus_invoke_fd(struct ubus_context *ctx, uint32_t obj, const char *method, struct blob_attr *msg, ubus_data_handler_t cb, void *priv, int timeout, int fd) {
 (void)ctx; (void)msg; (void)timeout; (void)fd;
 if (method && !strcmp(method, "get_second_auth_fail_list")) return -1;
 struct ubus_request req;
 memset(&req, 0, sizeof(req));
 req.priv = priv;
 cb(&req, 0, (struct blob_attr *)(uintptr_t)(obj == 100u ? 1u : 2u));
 return 0;
}
void *dlsym(void *handle, const char *sym) {
 (void)handle;
 if (!strcmp(sym, "ubus_connect")) return (void *)ubus_connect;
 if (!strcmp(sym, "ubus_lookup_id")) return (void *)ubus_lookup_id;
 if (!strcmp(sym, "ubus_invoke_fd")) return (void *)ubus_invoke_fd;
 if (!strcmp(sym, "ubus_free")) return (void *)ubus_free;
 if (!strcmp(sym, "blob_buf_init")) return (void *)blob_buf_init;
 if (!strcmp(sym, "blob_buf_free")) return (void *)blob_buf_free;
 if (!strcmp(sym, "blobmsg_add_json_from_string")) return (void *)blobmsg_add_json_from_string;
 if (!strcmp(sym, "blobmsg_format_json_with_cb")) return (void *)blobmsg_format_json_with_cb;
 return NULL;
}
"""


def write_text(path: Path, content: str, mode: int = 0o644) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")
    os.chmod(path, mode)


def main() -> int:
    tmp_root = Path(tempfile.mkdtemp(prefix="u60f-", dir="/tmp"))
    try:
        big_payload = (b"U60-Pro-Companion-FIPS180-4-" * 3701) + b"tail"
        (tmp_root / "big.bin").write_bytes(big_payload)
        expected_big_sha = hashlib.sha256(big_payload).hexdigest()

        ubus_stub_src = tmp_root / "ubus_stub.c"
        ubus_stub_src.write_text(UBUS_STUB_C, encoding="utf-8")
        panel_ubus_bin = tmp_root / "data/u60-panel/panel-ubus"
        panel_ubus_bin.parent.mkdir(parents=True, exist_ok=True)
        subprocess.run(
            [
                "cc", "-O2", "-Wall", "-Wextra",
                "-Ddlopen=u60_stub_dlopen", "-Ddlsym=u60_stub_dlsym",
                f"-I{ROOT / 'sdk/include'}",
                f"-I{PANEL_DIR}",
                f"-I{VENDOR_DIR}",
                str(PANEL_DIR / "panel-ubus.c"),
                str(ubus_stub_src),
                str(VENDOR_DIR / "cJSON.c"),
                "-o", str(panel_ubus_bin),
            ],
            check=True,
        )
        os.chmod(panel_ubus_bin, 0o755)

        wlan_bytes = b"mock-zte-topsw-wlan-binary"
        crypto_bytes = b"mock-libztecrypto-so"
        (tmp_root / "usr/bin").mkdir(parents=True, exist_ok=True)
        (tmp_root / "usr/lib").mkdir(parents=True, exist_ok=True)
        (tmp_root / "usr/bin/zte_topsw_wlan").write_bytes(wlan_bytes)
        (tmp_root / "usr/lib/libztecrypto.so").write_bytes(crypto_bytes)
        write_text(
            tmp_root / "data/u60-panel/wifi-password-verified",
            json.dumps({
                "wlan_sha256": hashlib.sha256(wlan_bytes).hexdigest(),
                "crypto_sha256": hashlib.sha256(crypto_bytes).hexdigest(),
            }),
            0o600,
        )

        (tmp_root / "tmp/.uci").mkdir(parents=True, exist_ok=True)
        write_text(
            tmp_root / "etc/config/zwrt_sleep",
            "config sleep 'other'\n\toption SysIdTime '99'\nconfig sleep 'ztmp_time'\n\toption SysIdTime '15'\n",
        )
        write_text(tmp_root / "data/u60-panel/network-profile", "clash\n")
        write_text(tmp_root / "data/u60-panel/tailscale-lan", "0\n")
        write_text(tmp_root / "data/u60-panel/tailscale-mode", "userspace\n")

        slot_ts = tmp_root / "data/u60-runtime/engines/tailscale/versions/1.102.4/bin/tailscaled"
        write_text(slot_ts, "#!/bin/sh\n", 0o755)
        ts_bin = tmp_root / "data/tailscale/bin/tailscaled"
        ts_bin.parent.mkdir(parents=True, exist_ok=True)
        os.symlink(str(slot_ts), ts_bin)
        write_text(tmp_root / "data/tailscale/tailscaled.pid", "4242\n")
        p42 = tmp_root / "proc/4242"
        p42.mkdir(parents=True, exist_ok=True)
        write_text(p42 / "comm", "tailscaled\n")
        os.symlink(os.path.realpath(slot_ts), p42 / "exe")
        cmdline = "\0".join([
            str(ts_bin),
            f"--state={tmp_root}/data/tailscale/tailscaled.state",
            f"--socket={tmp_root}/tmp/tailscale/tailscaled.sock",
            "--tun=tailscale0",
        ]) + "\0"
        (p42 / "cmdline").write_bytes(cmdline.encode())

        p51 = tmp_root / "proc/5151"
        p51.mkdir(parents=True, exist_ok=True)
        write_text(p51 / "comm", "adbd\n")
        write_text(tmp_root / "proc/stat", "cpu  100 0 30 800 0 0 0 0 0 0\n")
        write_text(tmp_root / "proc/sys/kernel/osrelease", "5.15.194-perf\n")
        write_text(tmp_root / "proc/mounts", "/dev/root /sbin/usb/compositions/usb_switch ext4 ro 0 0\n")

        g1 = tmp_root / "sys/kernel/config/usb_gadget/g1"
        (g1 / "functions/gsi.ecm").mkdir(parents=True, exist_ok=True)
        (g1 / "functions/ffs.adb").mkdir(parents=True, exist_ok=True)
        (g1 / "functions/ncm.0").mkdir(parents=True, exist_ok=True)
        (g1 / "configs/c.1").mkdir(parents=True, exist_ok=True)
        write_text(g1 / "functions/gsi.ecm/ifname", "ecm0\n")
        os.symlink("../../functions/gsi.ecm", g1 / "configs/c.1/f1")
        os.symlink("../../functions/ffs.adb", g1 / "configs/c.1/f2")
        write_text(g1 / "UDC", "a600000.dwc3\n")
        write_text(g1 / "idProduct", "0x1404\n")
        write_text(tmp_root / "sys/class/udc/a600000.dwc3/state", "configured\n")
        (tmp_root / "sys/class/net/ecm0/brport").mkdir(parents=True, exist_ok=True)
        write_text(tmp_root / "sys/class/net/ecm0/carrier", "1\n")
        os.symlink("../../br-lan", tmp_root / "sys/class/net/ecm0/master")

        write_text(tmp_root / "data/u60-panel/usb-macnet-enabled", "1\n")
        write_text(tmp_root / "data/u60-panel/compat-mode", "b31-ui-first\n")
        hook_bytes = b"#!/bin/sh\n# hook\n"
        write_text(tmp_root / "sbin/usb/compositions/usb_switch", hook_bytes.decode(), 0o755)
        write_text(tmp_root / "data/u60-panel/usb-macnet-hook.sh", hook_bytes.decode(), 0o755)

        c_src = tmp_root / "harness.c"
        c_bin = tmp_root / "harness"
        c_src.write_text(C_HARNESS, encoding="utf-8")

        subprocess.run(
            [
                "cc", "-O2", "-Wall", "-Wextra",
                f"-I{PANEL_DIR}",
                f"-I{VENDOR_DIR}",
                str(c_src),
                str(VENDOR_DIR / "cJSON.c"),
                "-lpthread",
                "-o", str(c_bin),
            ],
            check=True,
        )
        subprocess.run([str(c_bin), str(tmp_root), expected_big_sha], check=True)

        subprocess.run(
            [
                "cc", "-fsyntax-only", "-Wall", "-Wextra",
                f"-I{ROOT / 'sdk/include'}",
                f"-I{PANEL_DIR}",
                f"-I{VENDOR_DIR}",
                str(PANEL_DIR / "panel-ubus.c"),
            ],
            check=True,
        )
        print("PASS: panel-ubus.c batch IPC compiles cleanly with -Wall -Wextra against sdk/include")
        return 0
    finally:
        shutil.rmtree(tmp_root, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
