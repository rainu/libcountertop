#include "platform.h"
#include <dlfcn.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include <android/log.h>

#include "graphic.h"

#define TAG COUNTERTOP_PREFIX "-surface"
#define logw(...) __android_log_print(ANDROID_LOG_WARN, TAG, __VA_ARGS__)

typedef struct {
	int version, numFds, numInts;
	int data[];
} handle;

typedef struct base {
	int magic, version;
	void *reserved[4];
	void (*incRef)(struct base *);
	void (*decRef)(struct base *);
} base;

void graphic_close(graphic *g) {
	for (int i = 0; i < g->nfds; i++)
		if (g->data[i] >= 0) close(g->data[i]);
	g->nfds = 0;
}

#define GRAPHIC_BUFFER_BYTES 1024

extern void *gb_native(const void *self) __asm__("_ZNK7android13GraphicBuffer15getNativeBufferEv");
extern int gb_check(const void *self) __asm__("_ZNK7android13GraphicBuffer9initCheckEv");

#if __ANDROID_API__ >= 26
#define TAKE_UNREGISTERED_HANDLE 2

extern void gb_ctor(void *self, const handle *h, uint8_t method, uint32_t w, uint32_t hgt, int format, uint32_t layers,
	uint64_t usage, uint32_t stride) __asm__("_ZN7android13GraphicBufferC1EPK13native_handleNS0_16HandleWrapMethodEjjijyj");

void *graphic_wrap(graphic *g) {
	handle *h = malloc(sizeof(handle) + (size_t)(g->nfds + g->nints) * sizeof(int));
	void *gb = calloc(1, GRAPHIC_BUFFER_BYTES);
	if (!h || !gb) {
		free(h);
		free(gb);
		graphic_close(g);
		return NULL;
	}
	h->version = sizeof(handle);
	h->numFds = g->nfds;
	h->numInts = g->nints;
	memcpy(h->data, g->data, (size_t)(g->nfds + g->nints) * sizeof(int));
	gb_ctor(gb, h, TAKE_UNREGISTERED_HANDLE, (uint32_t)g->w, (uint32_t)g->h, g->format, 1, (uint32_t)g->usage,
		(uint32_t)g->stride);
	base *b = gb_native(gb);
	b->incRef(b);
	int st = gb_check(gb);
	if (st != 0) {
		logw("graphic: import of %dx%d format %d failed: %d", g->w, g->h, g->format, st);
		b->decRef(b);
		graphic_close(g);
		free(h);
		return NULL;
	}
	g->nfds = 0;
	return gb;
}
#else
extern void gb_ctor(void *self, uint32_t w, uint32_t hgt, int format, uint32_t usage, uint32_t stride, handle *h,
	bool keep) __asm__("_ZN7android13GraphicBufferC1EjjijjP13native_handleb");
extern int mapper_register(void *mapper, const handle *h) __asm__(
	"_ZN7android19GraphicBufferMapper14registerBufferEPK13native_handle");

void *graphic_wrap(graphic *g) {
	static void **mapper;
	if (!mapper) mapper = dlsym(RTLD_DEFAULT, "_ZN7android9SingletonINS_19GraphicBufferMapperEE9sInstanceE");
	handle *h = malloc(sizeof(handle) + (size_t)(g->nfds + g->nints) * sizeof(int));
	void *gb = calloc(1, GRAPHIC_BUFFER_BYTES);
	if (!mapper || !h || !gb) {
		logw("graphic: no buffer mapper");
		free(h);
		free(gb);
		graphic_close(g);
		return NULL;
	}
	h->version = sizeof(handle);
	h->numFds = g->nfds;
	h->numInts = g->nints;
	memcpy(h->data, g->data, (size_t)(g->nfds + g->nints) * sizeof(int));
	g->nfds = 0;
	gb_ctor(gb, (uint32_t)g->w, (uint32_t)g->h, g->format, (uint32_t)g->usage, (uint32_t)g->stride, h, true);
	base *b = gb_native(gb);
	b->incRef(b);
	int st = *mapper ? mapper_register(*mapper, h) : -1;
	if (st == 0) st = gb_check(gb);
	if (st != 0) {
		logw("graphic: import of %dx%d format %d failed: %d", g->w, g->h, g->format, st);
		b->decRef(b);
		return NULL;
	}
	return gb;
}
#endif

void *graphic_native(void *gb) { return gb_native(gb); }

void graphic_release(void *gb) {
	if (!gb) return;
	base *b = gb_native(gb);
	b->decRef(b);
}
