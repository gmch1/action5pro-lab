#ifndef AC204_WIFI_H
#define AC204_WIFI_H
#include <stdatomic.h>
enum { SEEN=1, CURRENT=2, PSK=4, SAVED=8, AUTO=16, TRUST=32, HAS_KEY=64 };
typedef struct {char name[64]; int freq, db; unsigned flags;} WifiRow;
typedef struct {char mode[8], ip[16], state[24]; int count; WifiRow rows[64];} WifiList;
extern _Atomic int wifi_visible,media_page;
int ssh_request(int enable);
int tools_request(const char *,const char *,char fields[5][64]);
int wifi_request(const char *op,const char *ssid,const char *key);
int wifi_snapshot(WifiList *list);
int wifi_parse(char *text,WifiList *out);
void wifi_poll(void);
#endif
