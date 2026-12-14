#ifndef QUOTADOCK_WEBVIEW_DARWIN_H
#define QUOTADOCK_WEBVIEW_DARWIN_H

#include <stdint.h>

char *qd_wkwebview_version(void);
void qd_wv_open(uintptr_t token,
                const char *uuidStr,
                const char *startURL,
                const char *title,
                int width,
                int height,
                int visible,
                int enforceNavAllowlist);
void qd_wv_eval(uintptr_t token, const char *script);
void qd_wv_close(uintptr_t token);
void qd_wv_clear_data(const char *uuidStr);

extern int qdWebviewAllowNavigation(uintptr_t token, char *url);
extern void qdWebviewURLEvent(uintptr_t token, char *url);
extern void qdWebviewNavigationBlocked(uintptr_t token, char *url);
extern void qdWebviewPageLoaded(uintptr_t token, char *url);
extern void qdWebviewPageFailed(uintptr_t token, char *errMsg);
extern void qdWebviewScriptMessage(uintptr_t token, char *body);
extern void qdWebviewWindowClosed(uintptr_t token);

#endif
