/* Adapted from AlliotTech/action-control (MIT). See LICENSE.AlliotTech. */
#define _GNU_SOURCE
#include "gui.h"
#include "wifi.h"
#include "sha256.h"
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <unistd.h>
#include <time.h>
#ifndef AC_REAL_IMAGE_PLUGIN
#define AC_REAL_IMAGE_PLUGIN "/usr/lib/libgui_image_loader.so"
#endif

AcStatus ac_status;
static pthread_once_t real_once=PTHREAD_ONCE_INIT, attach_once=PTHREAD_ONCE_INIT;
static int (*real_create)(const char *,void **);
static void *real_library,*ew_context;
static const uint32_t *ew_update_cycle;
static int menu_mode;
static char state_dir[256];
static _Atomic int attached;

static void load_original(void) {
    real_library=dlopen(AC_REAL_IMAGE_PLUGIN,RTLD_NOW|RTLD_LOCAL|RTLD_NODELETE);
    if(real_library)real_create=(int (*)(const char *,void **))dlsym(real_library,"gui_image_loader_create");
    if(!real_create)fprintf(stderr,"nas-gui: original image plugin unavailable: %s\n",dlerror());
}

static void user_event(void *unused,int32_t *changed) {
    (void)unused;
    atomic_fetch_add_explicit(&ac_status.callback_ticks,1,memory_order_relaxed);
    if(ew_update_cycle)atomic_store(&ac_status.ew_update_cycle,*ew_update_cycle);
    long tid=syscall(SYS_gettid);
    long expected=0;
    atomic_compare_exchange_strong(&ac_status.callback_tid,&expected,tid);
    if(expected && expected!=tid){atomic_store(&ac_status.error,4);return;}
    /* Read only after the framework has created its root, never wait in a factory. */
    void *root=NULL;
    memcpy(&root,ew_context,sizeof(root));
    atomic_store(&ac_status.root_ready,root!=NULL);
    if(root && menu_mode){
        ac_ui_tick(ew_context,changed);
        ac_status.completed_ticks++;
    }
}

static void *report_worker(void *unused) {
    (void)unused;
    char target[320],temporary[320];
    snprintf(target,sizeof(target),"%s/status.json",state_dir);
    snprintf(temporary,sizeof(temporary),"%s/status.tmp",state_dir);
#ifdef LAB_INPUT
    char control[320];
    snprintf(control,sizeof(control),"%s/command",state_dir);
#endif
    static char last_status[1024];int last_len=-1;
    for(;;) {
        poll_job();
        wifi_poll();
        observe();
#ifndef LAB_INPUT
        /* Keep an idle heartbeat without writing at the UI event rate. */
        static unsigned idle;
        if(ac_status.callback_ticks>5000 && !ac_status.panel_visible && ++idle%10) {
            usleep(500000);
            continue;
        }
#endif
        char buffer[1024];
        struct timespec sample;
        if(clock_gettime(CLOCK_MONOTONIC,&sample)){usleep(500000);continue;}
        unsigned long ms=(unsigned long)sample.tv_sec*1000+sample.tv_nsec/1000000;
        int n=snprintf(buffer,sizeof(buffer),"{\"pid\":%ld,\"attached\":%d,\"callback_ticks\":%lu,\"ew_update_cycle\":%u,\"callback_tid\":%ld,\"root_ready\":%d,\"panel_visible\":%d,\"menu_attached\":%d,\"clicks\":%d,\"entries\":%d,\"closes\":%d,\"menu_loads\":%d,\"native_items\":%d,\"width\":%d,\"height\":%d,\"control_found\":%d,\"touch_hits\":%d,\"command_result\":%d,\"error\":%d,\"nas\":%d,\"battery\":%d,\"free_gib\":%d,\"wireless\":%d,\"job\":%lu,\"completed_ticks\":%lu,\"scan_ticks\":%lu,\"monotonic_ms\":%lu,\"preview_idle\":%d,\"playback\":%d,\"shutting_down\":%d,\"ui_protocol\":1}\n",
            (long)getpid(),atomic_load(&attached),atomic_load(&ac_status.callback_ticks),atomic_load(&ac_status.ew_update_cycle),atomic_load(&ac_status.callback_tid),atomic_load(&ac_status.root_ready),atomic_load(&ac_status.panel_visible),atomic_load(&ac_status.menu_attached),atomic_load(&ac_status.clicks),atomic_load(&ac_status.entries),atomic_load(&ac_status.closes),atomic_load(&ac_status.menu_loads),atomic_load(&ac_status.native_items),atomic_load(&ac_status.root_width),atomic_load(&ac_status.root_height),atomic_load(&ac_status.control_found),atomic_load(&ac_status.touch_hits),atomic_load(&ac_status.command_result),ac_status.error,ac_status.nas,ac_status.battery,ac_status.free_gib,ac_status.wireless,(unsigned long)ac_status.job,
            ac_status.completed_ticks,ac_status.scan_ticks,ms,ac_status.preview_idle,ac_status.playback,ac_status.shutting_down);
        /* Publish complete snapshots on tmpfs. */
        int fd;
        if(n>0 && n<(int)sizeof(buffer) && (n!=last_len || memcmp(buffer,last_status,(size_t)n))) {
            fd=open(temporary,O_WRONLY|O_CREAT|O_TRUNC|O_CLOEXEC|O_NOFOLLOW,0600);
            if(fd>=0) {
                ssize_t written=write(fd,buffer,(size_t)n);
                close(fd);
                if(written==n){rename(temporary,target);memcpy(last_status,buffer,(size_t)n);last_len=n;}
            }
        }
#ifdef LAB_INPUT
        fd=atomic_load(&ac_status.command)?-1:open(control,O_RDONLY|O_CLOEXEC|O_NOFOLLOW);
        if(fd>=0) {
            char command[96]={0};ssize_t count=read(fd,command,sizeof(command)-1);close(fd);
            if(count>0) {
                int x1,y1,x2,y2,end=0;
                if(!strcmp(command,"settings\n"))atomic_store(&ac_status.command,3);
                else if(sscanf(command,"tap %d %d%n",&x1,&y1,&end)==2 && !strcmp(command+end,"\n") && x1>=0 && y1>=0 && x1<2048 && y1<2048) {
                    atomic_store(&ac_status.point_from,(uint64_t)(uint32_t)x1|((uint64_t)(uint32_t)y1<<32));
                    atomic_store(&ac_status.point_to,atomic_load(&ac_status.point_from));
                    atomic_store(&ac_status.command,4);
                }
                else if(sscanf(command,"swipe %d %d %d %d%n",&x1,&y1,&x2,&y2,&end)==4 && !strcmp(command+end,"\n") && x1>=0 && y1>=0 && x2>=0 && y2>=0 && x1<2048 && y1<2048 && x2<2048 && y2<2048) {
                    atomic_store(&ac_status.point_from,(uint64_t)(uint32_t)x1|((uint64_t)(uint32_t)y1<<32));
                    atomic_store(&ac_status.point_to,(uint64_t)(uint32_t)x2|((uint64_t)(uint32_t)y2<<32));
                    atomic_store(&ac_status.command,5);
                }
                unlink(control);
            }
        }
#endif
        usleep(500000);
    }
    return NULL;
}

static void attach_extension(void) {
    const char *directory="/run/ac204-nas-ui";
    struct stat st;
    if(lstat(directory,&st)||!S_ISDIR(st.st_mode)||st.st_uid!=0||(st.st_mode&0077))return;
    strcpy(state_dir,directory);
    ac_status.free_gib=-1;
    ac_status.battery=-1;
    char digest[65];
    if(ac_sha256_file("/proc/self/exe",digest) || strcmp(digest,"30eb933b1c2315984e150885124d277c13c1cef3194ba6c08cb3d4d1f6656db1")) {
        fprintf(stderr,"nas-gui: unsupported rear GUI fingerprint; using original plugin\n");return;
    }
    void *(*get_service)(void)=(void *(*)(void))dlsym(RTLD_DEFAULT,"get_gui_service_handle");
    void (*register_event)(void *,AcUserEvent,void *,int32_t *)=(void (*)(void *,AcUserEvent,void *,int32_t *))dlsym(RTLD_DEFAULT,"EwGuiRegisterUserEvent");
    if(!get_service || !register_event)return;
    ew_update_cycle=(const uint32_t *)dlsym(RTLD_DEFAULT,"EwUpdateCycle");
    if(!ew_update_cycle)return;
    void *service=get_service();
    if(!service)return;
    memcpy(&ew_context,service,sizeof(ew_context));
    if(!ew_context)return;
    void *slots[3];memcpy(slots,(char *)ew_context+0x70,sizeof(slots));
    if(slots[0]||slots[1]||slots[2]) {
        fprintf(stderr,"nas-gui: user event slot occupied; using original plugin\n");return;
    }
    menu_mode=1;
    if(menu_mode && ac_ui_prepare()) {atomic_store(&ac_status.error,2);menu_mode=0;}
    pthread_t worker;
    if(pthread_create(&worker,NULL,report_worker,NULL))return;
    pthread_detach(worker);
    atomic_thread_fence(memory_order_release);
    register_event(ew_context,user_event,NULL,NULL);
    atomic_store(&attached,1);
    fprintf(stderr,"nas-gui: registered %s callback\n",menu_mode?"menu":"probe");
}

__attribute__((visibility("default")))
int gui_image_loader_create(const char *parameters,void **out_interface) {
    pthread_once(&real_once,load_original);
    if(!real_create){if(out_interface)*out_interface=NULL;return -1001;}
    int result=real_create(parameters,out_interface);
    if(!result && out_interface && *out_interface) {pthread_once(&attach_once,attach_extension);}
    return result;
}
