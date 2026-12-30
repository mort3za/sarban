#pragma once

void nativeStart(void);
void nativeUpdate(const char *json);
void nativeNotify(const char *id, const char *title, const char *subtitle, const char *body);
