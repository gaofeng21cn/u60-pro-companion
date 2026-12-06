#ifndef PANEL_SHA256_H
#define PANEL_SHA256_H
/* Minimal FIPS 180-4 SHA-256 in pure C. Eliminates repeated sha256sum forks
 * during 10-second state polling while keeping sensitive inputs in memory. */
#include <stdint.h>
#include <stddef.h>
#include <string.h>
#include <fcntl.h>
#include <unistd.h>
#include <errno.h>
#include <sys/stat.h>

struct panel_sha256_ctx {
	uint32_t state[8];
	uint64_t bitlen;
	uint8_t buf[64];
	size_t buflen;
};

static void panel_sha256_wipe(void *p, size_t n) {
	volatile unsigned char *v = (volatile unsigned char *)p;
	while (n--) *v++ = 0;
}

static uint32_t panel_rotr32(uint32_t x, unsigned n) {
	return (x >> n) | (x << (32 - n));
}

static void panel_sha256_block(struct panel_sha256_ctx *c, const uint8_t data[64]) {
	static const uint32_t k[64] = {
		0x428a2f98u,0x71374491u,0xb5c0fbcfu,0xe9b5dba5u,0x3956c25bu,0x59f111f1u,0x923f82a4u,0xab1c5ed5u,
		0xd807aa98u,0x12835b01u,0x243185beu,0x550c7dc3u,0x72be5d74u,0x80deb1feu,0x9bdc06a7u,0xc19bf174u,
		0xe49b69c1u,0xefbe4786u,0x0fc19dc6u,0x240ca1ccu,0x2de92c6fu,0x4a7484aau,0x5cb0a9dcu,0x76f988dau,
		0x983e5152u,0xa831c66du,0xb00327c8u,0xbf597fc7u,0xc6e00bf3u,0xd5a79147u,0x06ca6351u,0x14292967u,
		0x27b70a85u,0x2e1b2138u,0x4d2c6dfcu,0x53380d13u,0x650a7354u,0x766a0abbu,0x81c2c92eu,0x92722c85u,
		0xa2bfe8a1u,0xa81a664bu,0xc24b8b70u,0xc76c51a3u,0xd192e819u,0xd6990624u,0xf40e3585u,0x106aa070u,
		0x19a4c116u,0x1e376c08u,0x2748774cu,0x34b0bcb5u,0x391c0cb3u,0x4ed8aa4au,0x5b9cca4fu,0x682e6ff3u,
		0x748f82eeu,0x78a5636fu,0x84c87814u,0x8cc70208u,0x90befffau,0xa4506cebu,0xbef9a3f7u,0xc67178f2u
	};
	uint32_t w[64], a, b, d, e, f, g, h, ch_v, maj_v, t1, t2;
	uint32_t cc;
	int i;
	for (i = 0; i < 16; i++) {
		w[i] = ((uint32_t)data[i * 4] << 24) | ((uint32_t)data[i * 4 + 1] << 16) |
		       ((uint32_t)data[i * 4 + 2] << 8) | (uint32_t)data[i * 4 + 3];
	}
	for (; i < 64; i++) {
		uint32_t s0 = panel_rotr32(w[i - 15], 7) ^ panel_rotr32(w[i - 15], 18) ^ (w[i - 15] >> 3);
		uint32_t s1 = panel_rotr32(w[i - 2], 17) ^ panel_rotr32(w[i - 2], 19) ^ (w[i - 2] >> 10);
		w[i] = w[i - 16] + s0 + w[i - 7] + s1;
	}
	a = c->state[0]; b = c->state[1]; cc = c->state[2]; d = c->state[3];
	e = c->state[4]; f = c->state[5]; g = c->state[6]; h = c->state[7];
	for (i = 0; i < 64; i++) {
		t1 = h + (panel_rotr32(e, 6) ^ panel_rotr32(e, 11) ^ panel_rotr32(e, 25)) +
		     ((e & f) ^ ((~e) & g)) + k[i] + w[i];
		ch_v = panel_rotr32(a, 2) ^ panel_rotr32(a, 13) ^ panel_rotr32(a, 22);
		maj_v = (a & b) ^ (a & cc) ^ (b & cc);
		t2 = ch_v + maj_v;
		h = g; g = f; f = e; e = d + t1;
		d = cc; cc = b; b = a; a = t1 + t2;
	}
	c->state[0] += a; c->state[1] += b; c->state[2] += cc; c->state[3] += d;
	c->state[4] += e; c->state[5] += f; c->state[6] += g; c->state[7] += h;
	panel_sha256_wipe(w, sizeof(w));
}

static void panel_sha256_init(struct panel_sha256_ctx *c) {
	c->state[0] = 0x6a09e667u; c->state[1] = 0xbb67ae85u;
	c->state[2] = 0x3c6ef372u; c->state[3] = 0xa54ff53au;
	c->state[4] = 0x510e527fu; c->state[5] = 0x9b05688cu;
	c->state[6] = 0x1f83d9abu; c->state[7] = 0x5be0cd19u;
	c->bitlen = 0;
	c->buflen = 0;
}

static void panel_sha256_update(struct panel_sha256_ctx *c, const void *in, size_t len) {
	const uint8_t *p = (const uint8_t *)in;
	while (len > 0) {
		size_t take = 64 - c->buflen;
		if (take > len) take = len;
		memcpy(c->buf + c->buflen, p, take);
		c->buflen += take;
		p += take;
		len -= take;
		if (c->buflen == 64) {
			panel_sha256_block(c, c->buf);
			c->bitlen += 512;
			c->buflen = 0;
		}
	}
}

static void panel_sha256_final_hex(struct panel_sha256_ctx *c, char hex_out[65]) {
	static const char hex[] = "0123456789abcdef";
	uint64_t total_bits = c->bitlen + (uint64_t)c->buflen * 8;
	int i;
	c->buf[c->buflen++] = 0x80;
	if (c->buflen > 56) {
		memset(c->buf + c->buflen, 0, 64 - c->buflen);
		panel_sha256_block(c, c->buf);
		c->buflen = 0;
	}
	memset(c->buf + c->buflen, 0, 56 - c->buflen);
	for (i = 0; i < 8; i++)
		c->buf[63 - i] = (uint8_t)(total_bits >> (i * 8));
	panel_sha256_block(c, c->buf);
	for (i = 0; i < 8; i++) {
		uint32_t v = c->state[i];
		hex_out[i * 8 + 0] = hex[(v >> 28) & 15];
		hex_out[i * 8 + 1] = hex[(v >> 24) & 15];
		hex_out[i * 8 + 2] = hex[(v >> 20) & 15];
		hex_out[i * 8 + 3] = hex[(v >> 16) & 15];
		hex_out[i * 8 + 4] = hex[(v >> 12) & 15];
		hex_out[i * 8 + 5] = hex[(v >> 8) & 15];
		hex_out[i * 8 + 6] = hex[(v >> 4) & 15];
		hex_out[i * 8 + 7] = hex[v & 15];
	}
	hex_out[64] = 0;
	panel_sha256_wipe(c, sizeof(*c));
}

static void panel_sha256_mem(const void *data, size_t len, char hex_out[65]) {
	struct panel_sha256_ctx ctx;
	panel_sha256_init(&ctx);
	panel_sha256_update(&ctx, data, len);
	panel_sha256_final_hex(&ctx, hex_out);
}

static int panel_sha256_file(const char *path, char hex_out[65]) {
	int fd = open(path, O_RDONLY | O_CLOEXEC);
	struct stat st;
	struct panel_sha256_ctx ctx;
	uint8_t buf[8192];
	if (fd < 0) return 0;
	if (fstat(fd, &st) < 0 || !S_ISREG(st.st_mode)) {
		close(fd);
		return 0;
	}
	panel_sha256_init(&ctx);
	for (;;) {
		ssize_t n = read(fd, buf, sizeof(buf));
		if (n < 0) {
			if (errno == EINTR) continue;
			close(fd);
			panel_sha256_wipe(&ctx, sizeof(ctx));
			panel_sha256_wipe(buf, sizeof(buf));
			return 0;
		}
		if (n == 0) break;
		panel_sha256_update(&ctx, buf, (size_t)n);
	}
	close(fd);
	panel_sha256_wipe(buf, sizeof(buf));
	panel_sha256_final_hex(&ctx, hex_out);
	return 1;
}
#endif
