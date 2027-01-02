#pragma once

void nativeStart(void);
void nativeUpdate(const char *json);
int nativeHasLight(void);
void nativeLight(const char *mode);
void nativeNotify(const char *id, const char *title, const char *subtitle, const char *body);
