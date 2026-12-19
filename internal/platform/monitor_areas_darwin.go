//go:build darwin

package platform

/*
#cgo darwin CFLAGS: -x objective-c
#cgo darwin LDFLAGS: -framework Cocoa

#include <Cocoa/Cocoa.h>
#include <dispatch/dispatch.h>

typedef struct {
	double x;
	double y;
	double w;
	double h;
} qv_rect;

typedef struct {
	qv_rect *out;
	int max;
	int count;
} qv_areas_ctx;

static double qv_virtual_top(void) {
	double top = 0.0;
	for (NSScreen *screen in [NSScreen screens]) {
		NSRect frame = [screen frame];
		double candidate = frame.origin.y + frame.size.height;
		if (candidate > top) {
			top = candidate;
		}
	}
	return top;
}

static void qv_areas_collect(void *raw) {
	qv_areas_ctx *ctx = (qv_areas_ctx *)raw;
	NSArray<NSScreen *> *screens = [NSScreen screens];
	double top = qv_virtual_top();
	NSUInteger count = [screens count];
	for (NSUInteger i = 0; i < count && ctx->count < ctx->max; i++) {
		NSRect visible = [[screens objectAtIndex:i] visibleFrame];
		qv_rect rect;
		rect.x = visible.origin.x;
		rect.y = top - (visible.origin.y + visible.size.height);
		rect.w = visible.size.width;
		rect.h = visible.size.height;
		ctx->out[ctx->count++] = rect;
	}
}

static int qv_screen_work_areas(qv_rect *out, int max) {
	qv_areas_ctx ctx = { out, max, 0 };
	if ([NSThread isMainThread]) {
		qv_areas_collect(&ctx);
		return ctx.count;
	}
	if (NSApp != nil && [NSApp isRunning]) {
		dispatch_sync_f(dispatch_get_main_queue(), &ctx, qv_areas_collect);
		return ctx.count;
	}
	@autoreleasepool {
		NSApplicationLoad();
		qv_areas_collect(&ctx);
	}
	return ctx.count;
}
*/
import "C"

import "math"

// MonitorWorkAreas reports each screen's visible frame (menu bar and Dock
// excluded) in top-left-origin virtual screen coordinates, primary screen first.
func MonitorWorkAreas() []Rect {
	var raw [16]C.qv_rect
	count := int(C.qv_screen_work_areas(&raw[0], C.int(len(raw))))
	if count <= 0 {
		return nil
	}
	areas := make([]Rect, 0, count)
	for _, rect := range raw[:count] {
		areas = append(areas, Rect{
			X:      int(math.Round(float64(rect.x))),
			Y:      int(math.Round(float64(rect.y))),
			Width:  int(math.Round(float64(rect.w))),
			Height: int(math.Round(float64(rect.h))),
		})
	}
	return areas
}
