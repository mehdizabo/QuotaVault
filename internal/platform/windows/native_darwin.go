//go:build darwin

package windows

/*
#cgo darwin CFLAGS: -x objective-c
#cgo darwin LDFLAGS: -framework Cocoa

#include <Cocoa/Cocoa.h>
#include <dispatch/dispatch.h>
#include <stdint.h>

// qd_rect mirrors the Go Rect: a top-left-origin screen rectangle in points.
typedef struct {
	double x;
	double y;
	double w;
	double h;
} qd_rect;

typedef void (*qd_task)(void *);

typedef struct {
	qd_task fn;
	void *ctx;
} qd_slot;

static void qd_slot_run(void *raw) {
	qd_slot *slot = (qd_slot *)raw;
	slot->fn(slot->ctx);
}

// qd_on_main runs a task with AppKit on the main thread. AppKit is not
// thread-safe and Fyne calls these helpers from scheduler and watcher
// goroutines, so every Cocoa call is marshalled. Before the run loop starts
// nothing is servicing the main queue, so instead of blocking forever the
// helper reports failure and the caller skips the call.
static int qd_on_main(qd_task fn, void *ctx) {
	qd_slot slot = { fn, ctx };
	if ([NSThread isMainThread]) {
		fn(ctx);
		return 1;
	}
	if (NSApp != nil && [NSApp isRunning]) {
		dispatch_sync_f(dispatch_get_main_queue(), &slot, qd_slot_run);
		return 1;
	}
	return 0;
}

// qd_virtual_top is the top edge of the whole screen arrangement in Cocoa's
// bottom-left-origin coordinates. Subtracting it converts any Cocoa rectangle
// to the top-left-origin coordinates the Windows implementation (and the
// persisted window position) speak.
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

static qd_rect qd_from_cocoa(NSRect frame) {
	qd_rect out;
	out.x = frame.origin.x;
	out.y = qd_virtual_top() - (frame.origin.y + frame.size.height);
	out.w = frame.size.width;
	out.h = frame.size.height;
	return out;
}

typedef struct {
	uintptr_t window;
	qd_rect rect;
	int ok;
} qd_frame_ctx;

static void qd_frame_task(void *raw) {
	qd_frame_ctx *ctx = (qd_frame_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	if (window == nil) {
		return;
	}
	ctx->rect = qd_from_cocoa([window frame]);
	ctx->ok = 1;
}

static int qd_window_frame(uintptr_t handle, qd_rect *out) {
	qd_frame_ctx ctx = { handle, { 0, 0, 0, 0 }, 0 };
	if (!qd_on_main(qd_frame_task, &ctx) || !ctx.ok) {
		return 0;
	}
	*out = ctx.rect;
	return 1;
}

typedef struct {
	uintptr_t window;
	double x;
	double y;
	int ok;
} qd_move_ctx;

static void qd_move_task(void *raw) {
	qd_move_ctx *ctx = (qd_move_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	if (window == nil) {
		return;
	}
	NSRect frame = [window frame];
	frame.origin.x = ctx->x;
	frame.origin.y = qd_virtual_top() - (ctx->y + frame.size.height);
	[window setFrame:frame display:YES];
	ctx->ok = 1;
}

static int qd_window_move(uintptr_t handle, double x, double y) {
	qd_move_ctx ctx = { handle, x, y, 0 };
	return qd_on_main(qd_move_task, &ctx) && ctx.ok;
}

typedef struct {
	double x;
	double y;
	int ok;
} qd_mouse_ctx;

static void qd_mouse_task(void *raw) {
	qd_mouse_ctx *ctx = (qd_mouse_ctx *)raw;
	NSPoint location = [NSEvent mouseLocation];
	ctx->x = location.x;
	ctx->y = qd_virtual_top() - location.y;
	ctx->ok = 1;
}

static int qd_mouse_position(double *x, double *y) {
	qd_mouse_ctx ctx = { 0, 0, 0 };
	if (!qd_on_main(qd_mouse_task, &ctx) || !ctx.ok) {
		return 0;
	}
	*x = ctx.x;
	*y = ctx.y;
	return 1;
}

typedef struct {
	uintptr_t window;
	int visible;
	int minimized;
	int key;
	int active;
	int ok;
} qd_state_ctx;

static void qd_state_task(void *raw) {
	qd_state_ctx *ctx = (qd_state_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	if (window == nil) {
		return;
	}
	ctx->visible = [window isVisible] ? 1 : 0;
	ctx->minimized = [window isMiniaturized] ? 1 : 0;
	ctx->key = [window isKeyWindow] ? 1 : 0;
	ctx->active = [NSApp isActive] ? 1 : 0;
	ctx->ok = 1;
}

static int qd_window_state(uintptr_t handle, qd_state_ctx *out) {
	qd_state_ctx ctx = { handle, 0, 0, 0, 0, 0 };
	if (!qd_on_main(qd_state_task, &ctx) || !ctx.ok) {
		return 0;
	}
	*out = ctx;
	return 1;
}

typedef struct {
	uintptr_t window;
	uintptr_t screen;
	double scale;
	int ok;
} qd_screen_ctx;

static void qd_screen_task(void *raw) {
	qd_screen_ctx *ctx = (qd_screen_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	NSScreen *screen = window != nil ? [window screen] : nil;
	if (screen == nil) {
		screen = [NSScreen mainScreen];
	}
	if (screen == nil) {
		return;
	}
	ctx->screen = (uintptr_t)screen;
	ctx->scale = [screen backingScaleFactor];
	ctx->ok = 1;
}

static int qd_window_screen(uintptr_t handle, uintptr_t *screen, double *scale) {
	qd_screen_ctx ctx = { handle, 0, 1.0, 0 };
	if (!qd_on_main(qd_screen_task, &ctx) || !ctx.ok) {
		return 0;
	}
	*screen = ctx.screen;
	*scale = ctx.scale;
	return 1;
}

typedef struct {
	uintptr_t window;
} qd_window_ctx;

static void qd_minimize_task(void *raw) {
	qd_window_ctx *ctx = (qd_window_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	if (window == nil) {
		return;
	}
	[window miniaturize:nil];
}

static void qd_window_minimize(uintptr_t handle) {
	qd_window_ctx ctx = { handle };
	qd_on_main(qd_minimize_task, &ctx);
}

typedef struct {
	uintptr_t window;
	int level;
} qd_level_ctx;

static void qd_level_task(void *raw) {
	qd_level_ctx *ctx = (qd_level_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	if (window == nil) {
		return;
	}
	[window setLevel:(NSWindowLevel)ctx->level];
	// A floating utility must not vanish when its app loses focus.
	[window setHidesOnDeactivate:NO];
}

static int qd_window_set_level(uintptr_t handle, int level) {
	qd_level_ctx ctx = { handle, level };
	return qd_on_main(qd_level_task, &ctx);
}

typedef struct {
	uintptr_t window;
	int was_visible;
} qd_cloak_ctx;

static void qd_cloak_task(void *raw) {
	qd_cloak_ctx *ctx = (qd_cloak_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	if (window == nil) {
		return;
	}
	ctx->was_visible = [window isVisible] ? 1 : 0;
	[window orderOut:nil];
}

// qd_window_cloak hides the window and reports whether it had been visible, so
// the matching uncloak can put back exactly the state it found.
static int qd_window_cloak(uintptr_t handle) {
	qd_cloak_ctx ctx = { handle, 0 };
	if (!qd_on_main(qd_cloak_task, &ctx)) {
		return -1;
	}
	return ctx.was_visible;
}

typedef struct {
	uintptr_t window;
	int restore;
} qd_uncloak_ctx;

static void qd_uncloak_task(void *raw) {
	qd_uncloak_ctx *ctx = (qd_uncloak_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	if (window == nil) {
		return;
	}
	// orderFront (not orderFrontRegardless) so a restored widget never steals
	// focus from whatever the user is doing.
	[window orderFront:nil];
}

static int qd_window_uncloak(uintptr_t handle, int restore) {
	if (!restore) {
		return 1;
	}
	qd_uncloak_ctx ctx = { handle, restore };
	return qd_on_main(qd_uncloak_task, &ctx);
}

// qd_style_task gives the GLFW borderless surface the look of a macOS utility:
// a titled window (so the window server supplies rounded corners and the
// standard shadow) with the title bar transparent, the title hidden, the
// whole content area extended under it, and the traffic lights suppressed.
// Keeping the titled style also keeps the window resizable and draggable.
static void qd_style_task(void *raw) {
	qd_window_ctx *ctx = (qd_window_ctx *)raw;
	NSWindow *window = (NSWindow *)ctx->window;
	if (window == nil) {
		return;
	}
	NSWindowStyleMask mask = [window styleMask];
	if ((mask & NSWindowStyleMaskTitled) == 0) {
		mask |= NSWindowStyleMaskTitled | NSWindowStyleMaskClosable |
			NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskFullSizeContentView;
		[window setStyleMask:mask];
	}
	[window setTitlebarAppearsTransparent:YES];
	[window setTitleVisibility:NSWindowTitleHidden];
	[window setMovableByWindowBackground:YES];
	[window setHasShadow:YES];
	[[window standardWindowButton:NSWindowCloseButton] setHidden:YES];
	[[window standardWindowButton:NSWindowMiniaturizeButton] setHidden:YES];
	[[window standardWindowButton:NSWindowZoomButton] setHidden:YES];
}

static int qd_configure_frameless(uintptr_t handle) {
	qd_window_ctx ctx = { handle };
	return qd_on_main(qd_style_task, &ctx);
}

typedef struct {
	int visible;
	int ok;
} qd_policy_ctx;

static void qd_policy_task(void *raw) {
	qd_policy_ctx *ctx = (qd_policy_ctx *)raw;
	NSApplicationActivationPolicy policy = ctx->visible
		? NSApplicationActivationPolicyRegular
		: NSApplicationActivationPolicyAccessory;
	// setActivationPolicy can answer NO while still applying the policy
	// (notably when called before the app finishes launching), so the applied
	// policy is what decides success.
	[NSApp setActivationPolicy:policy];
	ctx->ok = [NSApp activationPolicy] == policy ? 1 : 0;
}

// qd_set_activation_policy is the macOS equivalent of showing or hiding the
// taskbar button: Regular owns a Dock icon and menu bar, Accessory is a
// background utility whose window still takes focus when clicked.
static int qd_set_activation_policy(int visible) {
	qd_policy_ctx ctx = { visible, 0 };
	if (!qd_on_main(qd_policy_task, &ctx)) {
		return 0;
	}
	return ctx.ok;
}

typedef struct {
	qd_rect *out;
	int max;
	int count;
} qd_areas_ctx;

static void qd_areas_task(void *raw) {
	qd_areas_ctx *ctx = (qd_areas_ctx *)raw;
	NSArray<NSScreen *> *screens = [NSScreen screens];
	NSUInteger count = [screens count];
	for (NSUInteger i = 0; i < count && ctx->count < ctx->max; i++) {
		NSScreen *screen = [screens objectAtIndex:i];
		// visibleFrame excludes the menu bar and the Dock.
		ctx->out[ctx->count++] = qd_from_cocoa([screen visibleFrame]);
	}
}

static int qd_screen_work_areas(qd_rect *out, int max) {
	qd_areas_ctx ctx = { out, max, 0 };
	if (!qd_on_main(qd_areas_task, &ctx)) {
		return 0;
	}
	return ctx.count;
}
*/
import "C"

import (
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	fynedriver "fyne.io/fyne/v2/driver"
	"github.com/go-gl/glfw/v3.4/glfw"
)

// Cocoa window levels. The floating band keeps the widget above ordinary
// windows; the Dock and system panels live in higher bands.
const (
	nsNormalWindowLevel   = 0
	nsFloatingWindowLevel = 3
)

var (
	errNoNativeContext   = errors.New("Fyne window does not expose a native Cocoa window")
	errNoCocoaWindow     = errors.New("Cocoa window is unavailable")
	errAppKitUnavailable = errors.New("AppKit is not available on this thread yet")
	errNoScreen          = errors.New("window screen is unavailable")
)

// WindowController drives the Cocoa window Fyne created for QuotaDock.
//
// Fyne hands back the NSWindow through driver.MacWindowContext, which is the
// only handle that survives Fyne's own style bookkeeping; discovering the
// window through NSApp.windows breaks as soon as a popup or splash window
// exists. Every Cocoa call is marshalled to the main thread by the helpers in
// the preamble, because Fyne invokes this API from scheduler and watcher
// goroutines.
type WindowController struct {
	Window   fyne.Window
	NSWindow uintptr

	mu              sync.Mutex
	alwaysOnTop     bool
	cloakWasVisible bool
}

func NewWindowController(window fyne.Window) *WindowController {
	return &WindowController{Window: window}
}

// Bind captures the NSWindow Fyne owns and applies the frameless look before
// the first frame is painted.
func (c *WindowController) Bind() error {
	c.mu.Lock()
	bound := c.NSWindow
	c.mu.Unlock()
	if bound != 0 {
		return nil
	}
	native, ok := c.Window.(fynedriver.NativeWindow)
	if !ok {
		return errNoNativeContext
	}
	var handle uintptr
	native.RunNative(func(value any) {
		if context, ok := value.(fynedriver.MacWindowContext); ok {
			handle = context.NSWindow
		}
	})
	if handle == 0 {
		return errNoCocoaWindow
	}
	c.mu.Lock()
	c.NSWindow = handle
	c.mu.Unlock()
	if C.qd_configure_frameless(C.uintptr_t(handle)) == 0 {
		return errAppKitUnavailable
	}
	return nil
}

func (c *WindowController) handle() (uintptr, error) {
	c.mu.Lock()
	handle := c.NSWindow
	c.mu.Unlock()
	if handle != 0 {
		return handle, nil
	}
	if err := c.Bind(); err != nil {
		return 0, err
	}
	c.mu.Lock()
	handle = c.NSWindow
	c.mu.Unlock()
	if handle == 0 {
		return 0, errNoCocoaWindow
	}
	return handle, nil
}

func cocoaBool(value bool) C.int {
	if value {
		return 1
	}
	return 0
}

func points(value C.double) int {
	return int(math.Round(float64(value)))
}

// ConfigureFrameless hides the title bar chrome while keeping the window a
// standard titled window, so macOS supplies the rounded corners, the shadow
// and normal dragging/resizing behavior.
func (c *WindowController) ConfigureFrameless() error {
	handle, err := c.handle()
	if err != nil {
		return err
	}
	if C.qd_configure_frameless(C.uintptr_t(handle)) == 0 {
		return errAppKitUnavailable
	}
	return nil
}

// ApplyRoundedCorners is a no-op beyond the frameless setup: a titled window is
// rounded by the window server at a radius close to the requested one, whereas
// layer-masking the GL surface would force it into layer backing and break the
// OpenGL view Fyne renders into.
func (c *WindowController) ApplyRoundedCorners(int) error {
	return c.ConfigureFrameless()
}

func (c *WindowController) MoveBy(dx, dy int) error {
	if dx == 0 && dy == 0 {
		return nil
	}
	current, err := c.Position()
	if err != nil {
		return err
	}
	return c.MoveTo(current.X+dx, current.Y+dy)
}

func (*WindowController) CursorPos() (int, int, error) {
	var x, y C.double
	if C.qd_mouse_position(&x, &y) == 0 {
		return 0, 0, errAppKitUnavailable
	}
	return points(x), points(y), nil
}

func (c *WindowController) MoveTo(x, y int) error {
	handle, err := c.handle()
	if err != nil {
		return err
	}
	if C.qd_window_move(C.uintptr_t(handle), C.double(x), C.double(y)) == 0 {
		return errAppKitUnavailable
	}
	return nil
}

func (c *WindowController) Minimize() {
	handle, err := c.handle()
	if err != nil {
		return
	}
	C.qd_window_minimize(C.uintptr_t(handle))
	_ = c.TrimWorkingSet()
}

func (c *WindowController) state() (C.qd_state_ctx, bool) {
	var state C.qd_state_ctx
	handle, err := c.handle()
	if err != nil {
		return state, false
	}
	if C.qd_window_state(C.uintptr_t(handle), &state) == 0 {
		return state, false
	}
	return state, true
}

func (c *WindowController) IsForeground() bool {
	state, ok := c.state()
	if !ok {
		return false
	}
	return state.active != 0 && state.key != 0
}

func (c *WindowController) IsVisible() bool {
	state, ok := c.state()
	if !ok {
		return false
	}
	return state.visible != 0 && state.minimized == 0
}

func (c *WindowController) DPIScale() float64 {
	handle, err := c.handle()
	if err != nil {
		return 1
	}
	var screen C.uintptr_t
	var scale C.double
	if C.qd_window_screen(C.uintptr_t(handle), &screen, &scale) == 0 || screen == 0 {
		return 1
	}
	if scale <= 0 {
		return 1
	}
	return float64(scale)
}

// TrimWorkingSet has no macOS equivalent: the kernel trims a process's resident
// pages on its own, and there is no public API to ask for it.
func (*WindowController) TrimWorkingSet() error { return nil }

func (c *WindowController) SetAlwaysOnTop(enabled bool) error {
	c.mu.Lock()
	c.alwaysOnTop = enabled
	c.mu.Unlock()
	handle, err := c.handle()
	if err != nil {
		return err
	}
	level := nsNormalWindowLevel
	if enabled {
		level = nsFloatingWindowLevel
	}
	if C.qd_window_set_level(C.uintptr_t(handle), C.int(level)) == 0 {
		return errAppKitUnavailable
	}
	return nil
}

// Monitor reports the screen holding most of the window. NSScreen pointers stay
// stable for a display configuration, which is all monitor-state tracking needs.
func (c *WindowController) Monitor() (uintptr, error) {
	handle, err := c.handle()
	if err != nil {
		return 0, err
	}
	var screen C.uintptr_t
	var scale C.double
	if C.qd_window_screen(C.uintptr_t(handle), &screen, &scale) == 0 || screen == 0 {
		return 0, errNoScreen
	}
	return uintptr(screen), nil
}

// FullscreenCover reports no cover on macOS. A native fullscreen app owns its
// own Space, so the widget is not on screen to be covered, and detecting
// borderless fullscreen games would need a CoreGraphics window walk this
// widget does not need to yield to.
func (*WindowController) FullscreenCover() (uintptr, error) { return 0, nil }

// LowerBelow drops the widget out of the floating band without taking focus.
func (c *WindowController) LowerBelow(uintptr) error {
	handle, err := c.handle()
	if err != nil {
		return err
	}
	if C.qd_window_set_level(C.uintptr_t(handle), C.int(nsNormalWindowLevel)) == 0 {
		return errAppKitUnavailable
	}
	return nil
}

// RaiseTopmost re-enters the floating band, but only while the user asked for
// always-on-top: yielding must not silently promote a window the user pinned to
// the normal level.
func (c *WindowController) RaiseTopmost() error {
	c.mu.Lock()
	enabled := c.alwaysOnTop
	c.mu.Unlock()
	handle, err := c.handle()
	if err != nil {
		return err
	}
	level := nsNormalWindowLevel
	if enabled {
		level = nsFloatingWindowLevel
	}
	if C.qd_window_set_level(C.uintptr_t(handle), C.int(level)) == 0 {
		return errAppKitUnavailable
	}
	return nil
}

// SetTaskbarVisible switches between a Dock-icon app and a menu-bar-style
// background utility.
func (*WindowController) SetTaskbarVisible(visible bool) error {
	if C.qd_set_activation_policy(cocoaBool(visible)) == 0 {
		return errAppKitUnavailable
	}
	return nil
}

func (c *WindowController) Position() (Rect, error) {
	handle, err := c.handle()
	if err != nil {
		return Rect{}, err
	}
	var rect C.qd_rect
	if C.qd_window_frame(C.uintptr_t(handle), &rect) == 0 {
		return Rect{}, errAppKitUnavailable
	}
	return Rect{X: points(rect.x), Y: points(rect.y), Width: points(rect.w), Height: points(rect.h)}, nil
}

func (c *WindowController) Restore(saved Rect) error {
	current, err := c.Position()
	if err != nil {
		return err
	}
	saved.Width, saved.Height = current.Width, current.Height
	target := RestoreRect(saved, MonitorWorkAreas())
	return c.MoveTo(target.X, target.Y)
}

// SetCloaked hides the window around display changes and puts it back only if
// it was visible before, so cloaking during a resize cannot resurrect a window
// the user had hidden.
func (c *WindowController) SetCloaked(cloaked bool) error {
	handle, err := c.handle()
	if err != nil {
		return err
	}
	if cloaked {
		wasVisible := C.qd_window_cloak(C.uintptr_t(handle))
		if wasVisible < 0 {
			return errAppKitUnavailable
		}
		c.mu.Lock()
		c.cloakWasVisible = wasVisible != 0
		c.mu.Unlock()
		return nil
	}
	c.mu.Lock()
	restore := c.cloakWasVisible
	c.cloakWasVisible = false
	c.mu.Unlock()
	if C.qd_window_uncloak(C.uintptr_t(handle), cocoaBool(restore)) == 0 {
		return errAppKitUnavailable
	}
	return nil
}

// MonitorWorkAreas reports each screen's visible frame (menu bar and Dock
// excluded) in top-left-origin virtual screen coordinates. The primary screen
// comes first, matching the Windows implementation and RestoreRect.
func MonitorWorkAreas() []Rect {
	var raw [16]C.qd_rect
	count := int(C.qd_screen_work_areas(&raw[0], C.int(len(raw))))
	if count <= 0 {
		return nil
	}
	areas := make([]Rect, 0, count)
	for _, rect := range raw[:count] {
		areas = append(areas, Rect{
			X:      points(rect.x),
			Y:      points(rect.y),
			Width:  points(rect.w),
			Height: points(rect.h),
		})
	}
	return areas
}

// WaitForDisplay blocks until GLFW reports at least one monitor. While the
// login session is locked or the displays are asleep macOS hides the monitor
// list from the process, and Fyne's window centering dereferences the primary
// monitor without a nil check; waiting here shows the widget once the session
// is usable again instead of crashing at launch.
func WaitForDisplay() {
	waiting := false
	for len(glfw.GetMonitors()) == 0 {
		if !waiting {
			slog.Info("display is not available yet; waiting before showing the window")
			waiting = true
		}
		time.Sleep(500 * time.Millisecond)
	}
}
