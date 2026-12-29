// Only called by the background worker. No credentials or file transfers.
#define _GNU_SOURCE
#include "gui.h"
#include <arpa/inet.h>
#include <errno.h>
#include <ifaddrs.h>
#include <net/if.h>
#include <poll.h>
#include <stdio.h>
#include <string.h>
#include <sys/statvfs.h>
#include <unistd.h>

static int wifi_address(struct in_addr *local) {
    struct ifaddrs *interfaces;
    if(getifaddrs(&interfaces))return 0;
    int found=0;
    for(struct ifaddrs *it=interfaces;it;it=it->ifa_next) {
        if(!it->ifa_addr || it->ifa_addr->sa_family!=AF_INET ||
           !(it->ifa_flags&IFF_RUNNING) || strcmp(it->ifa_name,"wlan0"))continue;
        *local=((struct sockaddr_in *)it->ifa_addr)->sin_addr;
        found=1;
        break;
    }
    freeifaddrs(interfaces);
    return found;
}

static int free_space(void) {
    FILE *fp=fopen("/proc/self/mountinfo","r");
    if(!fp)return -1;
    char line[1024],mount[128];
    int mounted=0;
    while(fgets(line,sizeof(line),fp)) {
        if(sscanf(line,"%*s %*s %*s %*s %127s",mount)==1 &&
           !strcmp(mount,"/mnt/media_rw/emulated")) {mounted=1;break;}
    }
    fclose(fp);
    struct statvfs fs;
    if(!mounted || statvfs("/mnt/media_rw/emulated",&fs))return -1;
    return (int)(((uint64_t)fs.f_bavail*fs.f_frsize)>>30);
}

void observe(void) {
    static unsigned ticks;

    if(ticks++ % (ac_status.panel_visible?2:10))return;
    int battery=-1;
    FILE *fp=fopen("/sys/class/power_supply/battery/capacity","r");
    if(fp) {
        if(fscanf(fp,"%d",&battery)!=1 || battery<0 || battery>100)battery=-1;
        fclose(fp);
    }
    ac_status.battery=battery;
    ac_status.free_gib=free_space();
    struct in_addr addr={0};
    int up=wifi_address(&addr);
    ac_status.wireless=up;
}
