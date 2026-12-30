#include <stdint.h>

typedef struct {
	int w, h, stride, format, usage;
	int nfds, nints;
	int data[];
} graphic;

void *graphic_wrap(graphic *g);
void *graphic_native(void *gb);
void graphic_release(void *gb);
void graphic_close(graphic *g);
