//go:build darwin

package windows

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
} qd_rect;

typedef struct {
	qd_rect *out;
	int max;
	int count;
} qd_areas_ctx;

static double qd_virtual_top(void) {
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

static void qd_areas_collect(void *raw) {
	qd_areas_ctx *ctx = (qd_areas_ctx *)raw;
	NSArray<NSScreen *> *screens = [NSScreen screens];
	double top = qd_virtual_top();
	NSUInteger count = [screens count];
	for (NSUInteger i = 0; i < count && ctx->count < ctx->max; i++) {
		NSRect visible = [[screens objectAtIndex:i] visibleFrame];
		qd_rect rect;
		rect.x = visible.origin.x;
		rect.y = top - (visible.origin.y + visible.size.height);
		rect.w = visible.size.width;
		rect.h = visible.size.height;
		ctx->out[ctx->count++] = rect;
	}
}

static int qd_screen_work_areas(qd_rect *out, int max) {
	qd_areas_ctx ctx = { out, max, 0 };
	if ([NSThread isMainThread]) {
		qd_areas_collect(&ctx);
		return ctx.count;
	}
	if (NSApp != nil && [NSApp isRunning]) {
		dispatch_sync_f(dispatch_get_main_queue(), &ctx, qd_areas_collect);
		return ctx.count;
	}
	@autoreleasepool {
		NSApplicationLoad();
		qd_areas_collect(&ctx);
	}
	return ctx.count;
}
*/
import "C"

import "math"

// MonitorWorkAreas reports each screen's visible frame (menu bar and Dock
// excluded) in top-left-origin virtual screen coordinates, primary screen first.
func MonitorWorkAreas() []Rect {
	var raw [16]C.qd_rect
	count := int(C.qd_screen_work_areas(&raw[0], C.int(len(raw))))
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
