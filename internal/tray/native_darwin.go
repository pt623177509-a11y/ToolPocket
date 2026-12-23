//go:build darwin && cgo

package tray

import "github.com/vivaui/viva/app"

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// 菜单栏跟踪循环可能吞掉 Viva 投递的 NSEvent 关闭消息；主队列不会。
static int trayCloseQuickPanel(void) {
    for (NSWindow *candidate in [NSApp windows]) {
        if (candidate.isVisible && [NSStringFromClass([candidate class]) isEqualToString:@"VivaPanel"]) {
            dispatch_async(dispatch_get_main_queue(), ^{ [candidate close]; });
            return YES;
        }
    }
    return NO;
}

static void trayResizeQuickPanel(double width, double height) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSWindow *win = nil;
        for (NSWindow *cand in [NSApp windows]) {
            if (cand.isVisible && [NSStringFromClass([cand class]) isEqualToString:@"VivaPanel"]) {
                win = cand;
                break;
            }
        }
        if (win == nil) {
            return;
        }
        NSRect f = win.frame;
        f.origin.y = f.origin.y + f.size.height - height;
        f.size.width = width;
        f.size.height = height;
        NSScreen *screen = win.screen ?: NSScreen.mainScreen;
        if (screen != nil) {
            NSRect vis = screen.visibleFrame;
            if (f.size.width > vis.size.width) { f.size.width = vis.size.width; }
            if (f.size.height > vis.size.height) { f.size.height = vis.size.height; }
            f.origin.x = MAX(vis.origin.x, MIN(f.origin.x, NSMaxX(vis) - f.size.width));
            f.origin.y = MAX(vis.origin.y, MIN(f.origin.y, NSMaxY(vis) - f.size.height));
        }
        [win setFrame:f display:YES];
    });
}
*/
import "C"

// resizeQuickPanelNatively resizes the borderless panel natively. Window.SetSize
// is a no-op for macOS panels because their style mask is not resizable.
func resizeQuickPanelNatively(_ *app.Window, width, height int) {
	C.trayResizeQuickPanel(C.double(width), C.double(height))
}

func init() {
	resizeQuickWindow = resizeQuickPanelNatively
	closeQuickWindow = func(w *app.Window) {
		if C.trayCloseQuickPanel() == 0 {
			w.Close()
		}
	}
}
