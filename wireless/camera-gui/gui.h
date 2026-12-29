/* Adapted from AlliotTech/action-control (MIT). See LICENSE.AlliotTech. */
#ifndef AC_GUI_H
#define AC_GUI_H
#include <stdint.h>
#include <stdatomic.h>

/* Recovered only for the AC204 executable fingerprint checked by plugin.c. */
typedef struct { int32_t x1,y1,x2,y2; } AcRect;
typedef struct { int32_t x,y; } AcPoint;
typedef struct { void *object; void (*method)(void *,void *); } AcSlot;
_Static_assert(sizeof(AcRect)==16,"EW rectangle ABI");
_Static_assert(sizeof(AcPoint)==8,"EW point ABI");
_Static_assert(sizeof(AcSlot)==16,"EW slot ABI");
typedef void (*AcUserEvent)(void *,int32_t *);

typedef struct {
    _Atomic unsigned long callback_ticks;
    _Atomic uint32_t ew_update_cycle;
    _Atomic long callback_tid;
    _Atomic int root_ready;
    _Atomic int command;
    _Atomic int panel_visible;
    _Atomic int menu_attached;
    _Atomic int clicks;
    _Atomic int entries;
    _Atomic int closes;
    _Atomic int menu_loads;
    _Atomic int native_items;
    _Atomic int root_width;
    _Atomic int root_height;
    _Atomic int control_found;
    _Atomic int touch_hits;
    _Atomic int command_result;
    _Atomic uint64_t point_from;
    _Atomic uint64_t point_to;
    _Atomic int error;
    _Atomic uint64_t job;
    _Atomic int operation; /* idle, start or cancel */
    _Atomic int shutdown;
    _Atomic int nas;
    _Atomic int playback,mark;
    _Atomic int battery;
    _Atomic int free_gib;
    _Atomic int wireless;
} AcStatus;

extern AcStatus ac_status;
int ac_ui_prepare(void);
void ac_ui_tick(void *ew_context,int32_t *changed);
void observe(void);
void poll_job(void);
uint64_t parse_job(const char *);
enum Phase {OFFLINE,IDLE,CONNECTING,SCAN,UPLOAD,VERIFY,RECHECK,STOPPING,VERIFIED,
            CANCELLED,EMPTY,CONFLICT,CHANGED,DEFERRED,FAILED,PAIRING,COUNTDOWN,RESTORING,RESTORE_FAILED,STORAGE,
  NETWORK,UNCONFIGURED,SAVE_FAILED,INTERRUPTED,PREVIOUS,CONFIGURED,CHECKED,VALIDATING,FULL,PAUSED,AUTH_FAILED,NO_SHARE,UNREACHABLE,MISMATCH,DENIED,
            NO_POWER,HOT,LOW,SHOOTING,CLEANUP_FAILED,POWERDOWN};
typedef struct {
    char date[16],phase[20];
    long long size,sent,seconds,resumed;
    int files,verified,uploaded,existing;
} HistoryRow;
typedef struct {
    int pending,audit;
    long long bytes,free,size,sent,rate,eta;
    int files,verified,uploaded,existing;
    long long offset;
    int count;
    HistoryRow rows[32];
} Metrics;
int copy_metrics(Metrics *);
int parse_metrics(char *,Metrics *);
typedef struct {int size;char fingerprint[13],endpoint[24],pin[9];unsigned char matrix[57*57];} PairCode;
int copy_code(PairCode *out);
#endif
